package explanation

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/VolkovDani/project-creator/internal/project"
)

// The queue stores only request parameters and the identity of the two cached
// axes. The worker must load the authorized source again before inference.
type job struct {
	workspace, id string
	fingerprint   []byte
	request       Request
	lease         time.Time
}

func fingerprint(digests map[Axis][]byte) []byte {
	h := sha256.New()
	for _, axis := range axes {
		h.Write(digests[axis])
	}
	return h.Sum(nil)
}

// Submit is idempotent for a workspace and request ID. A new ID explicitly
// retries a terminal failure. Polls never consume a generation allowance.
func (s *Service) Submit(ctx context.Context, w string, req Request, id string, cancel bool) (*Result, string, []project.FieldError, error) {
	key, _, status, fields, err := s.prepare(ctx, w, req)
	if err != nil || status != "ready" {
		return nil, status, fields, err
	}
	if len(id) > 128 || (cancel && id == "") {
		return nil, "stale", nil, nil
	}
	legacy := id == ""
	if legacy {
		id = rand.Text()
	}
	digests := axisKeys(key)
	j := job{workspace: w, id: id, request: req, fingerprint: fingerprint(digests)}
	result, status, err := s.lookup(ctx, j, key, digests)
	if err != nil || (status != "" && !(cancel && status == "pending")) {
		return result, status, nil, err
	}
	status, err = s.enqueue(ctx, j, cancel)
	if err == nil && status == "ready" {
		// A concurrent submission with this ID finished during admission.
		result, status, err = s.lookup(ctx, j, key, digests)
	}
	if err != nil || status != "pending" {
		return result, status, nil, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	if !legacy {
		return nil, "pending", nil, nil
	}

	// Older clients expect an immediate result for fast providers. Bound the
	// compatibility wait well below the gateway timeout even on a cache miss.
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, failureStatus(ctx.Err()), nil, nil
		case <-timer.C:
			return nil, "pending", nil, nil
		case <-poll.C:
			result, status, err = s.lookup(ctx, j, key, digests)
			if status == "ready" && err == nil {
				if current, err := s.checkCurrent(ctx, key); err != nil || current != "ready" {
					return nil, current, nil, err
				}
			}
			if status != "pending" || err != nil {
				return result, status, nil, err
			}
		}
	}
}

func (s *Service) lookup(ctx context.Context, j job, key cacheKey, digests map[Axis][]byte) (*Result, string, error) {
	var status string
	var stored []byte
	err := s.db.QueryRowContext(ctx, `SELECT status,fingerprint FROM classification_explanation_jobs WHERE workspace=$1 AND request_id=$2`, j.workspace, j.id).Scan(&status, &stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	if err == nil {
		if !bytes.Equal(stored, j.fingerprint) {
			return nil, "stale", nil
		}
		if status != "ready" {
			return nil, status, nil
		}
	}
	results, err := s.cachedAxes(ctx, key, digests)
	if err != nil {
		return nil, "", err
	}
	if len(results) == len(axes) {
		result := CombineAxes(results[MeaningAxis], results[FormAxis], key.request.Target.Locale)
		return &result, "ready", nil
	}
	if status == "ready" {
		return nil, "stale", nil // Cache expired or was cleared.
	}
	return nil, "", nil
}

func (s *Service) enqueue(ctx context.Context, j job, cancel bool) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Serialize admission per workspace. A cancellation arriving before the
	// original submission leaves a tombstone so it cannot start later.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(482,hashtext($1))`, j.workspace); err != nil {
		return "", err
	}
	data, err := json.Marshal(j.request)
	if err != nil {
		return "", err
	}
	var status string
	err = tx.QueryRowContext(ctx, `
 INSERT INTO classification_explanation_jobs(workspace,request_id,project_id,requirement_id,request,fingerprint,status)
 SELECT $1,$2,$3,$4,$5,$6,CASE WHEN $7 THEN 'cancelled' ELSE 'pending' END
 WHERE (SELECT count(*) FROM classification_explanation_jobs WHERE workspace=$1 AND
   (created_at>now()-interval '1 minute' OR status='pending'))<$8
 OR EXISTS(SELECT FROM classification_explanation_jobs WHERE workspace=$1 AND request_id=$2)
 ON CONFLICT(workspace,request_id) DO UPDATE SET status=
 CASE WHEN $7 AND classification_explanation_jobs.status='pending' THEN 'cancelled' ELSE classification_explanation_jobs.status END
 WHERE classification_explanation_jobs.fingerprint=$6
 RETURNING status`, j.workspace, j.id, j.request.ProjectID, j.request.RequirementID, data, j.fingerprint, cancel, callsPerMinute).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "busy", nil
	}
	if err != nil {
		return "", err
	}
	return status, tx.Commit()
}

func (s *Service) Start(workspaces []string) {
	ctx, stop := context.WithCancel(context.Background())
	s.stop = stop
	s.done = make(chan struct{})
	s.wake = make(chan struct{}, 1)
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		cleanup := time.NewTicker(time.Hour)
		defer cleanup.Stop()
		for ctx.Err() == nil {
			if s.runNext(ctx, workspaces) {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-s.wake:
			case <-cleanup.C:
				s.db.ExecContext(ctx, `DELETE FROM classification_explanation_jobs WHERE status<>'pending' AND created_at<now()-interval '1 day'`)
			}
		}
	}()
}

func (s *Service) Close() {
	if s.stop != nil {
		s.stop()
		<-s.done
	}
}

func (s *Service) runNext(ctx context.Context, workspaces []string) bool {
	var j job
	var raw []byte
	err := s.db.QueryRowContext(ctx, `
 UPDATE classification_explanation_jobs SET lease_until=clock_timestamp()+interval '200 seconds'
 WHERE (workspace,request_id)=(SELECT workspace,request_id FROM classification_explanation_jobs
 WHERE workspace=ANY($1) AND status='pending' AND (lease_until IS NULL OR lease_until<now())
 ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING workspace,request_id,request,fingerprint,lease_until`, workspaces).Scan(&j.workspace, &j.id, &raw, &j.fingerprint, &j.lease)
	if err != nil {
		return false
	}
	status := "unavailable"
	if json.Unmarshal(raw, &j.request) == nil {
		status = s.execute(ctx, j)
	}
	if ctx.Err() != nil {
		status = "pending"
	}
	finish, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_, err = s.db.ExecContext(finish, `UPDATE classification_explanation_jobs SET status=$4,lease_until=NULL
 WHERE workspace=$1 AND request_id=$2 AND lease_until=$3 AND status='pending'`, j.workspace, j.id, j.lease, status)
	return err == nil
}

func (s *Service) execute(ctx context.Context, j job) string {
	key, source, status, _, err := s.prepare(ctx, j.workspace, j.request)
	if err != nil {
		return "unavailable"
	}
	if status != "ready" {
		return status
	}
	if !bytes.Equal(j.fingerprint, fingerprint(axisKeys(key))) {
		return "stale"
	}
	call, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-call.Done():
				return
			case <-tick.C:
				var active bool
				if err := s.db.QueryRowContext(call, `SELECT EXISTS(SELECT FROM classification_explanation_jobs WHERE workspace=$1 AND request_id=$2 AND status='pending' AND lease_until=$3)`, j.workspace, j.id, j.lease).Scan(&active); err != nil || !active {
					cancel()
					return
				}
			}
		}
	}()
	_, status, _, err = s.explainCachedAxes(call, key, source, &j)
	cancel()
	<-done
	if err != nil {
		return "unavailable"
	}
	return status
}
