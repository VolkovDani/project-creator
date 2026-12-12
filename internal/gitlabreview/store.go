package gitlabreview

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/VolkovDani/project-creator/internal/project"
	"github.com/VolkovDani/project-creator/internal/requirement"
)

func (s *Service) save(ctx context.Context, p string, report Report, started time.Time) (int32, error) {
	scope := s.scope(p)
	snapshot := hash(report)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil {
		return 0, err
	}
	var active bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM gitlab_runs WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND started_at=$4 AND status='running')`, s.owner, p, scope, started).Scan(&active); err != nil {
		return 0, err
	}
	if !active {
		return 0, context.Canceled
	}
	var prev Report
	var raw []byte
	var old string
	err = tx.QueryRowContext(ctx, `SELECT snapshot,report FROM gitlab_reviews
 WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND issue=$4 AND current FOR UPDATE`, s.owner, p, scope, report.Issue).Scan(&old, &raw)
	if err == nil {
		if old == snapshot {
			return 0, nil
		}
		if err = json.Unmarshal(raw, &prev); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE gitlab_reviews SET current=false WHERE id=$1`, prev.ID); err != nil {
			return 0, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	report.ID = rand.Text()
	raw, err = json.Marshal(report)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gitlab_reviews(id,workspace,project_id,scope,issue,snapshot,report)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, report.ID, s.owner, p, scope, report.Issue, snapshot, raw)
	if err != nil {
		return 0, err
	}
	var created int32
	for _, draft := range report.Proposals {
		if slices.ContainsFunc(prev.Proposals, func(old Proposal) bool { return old.ID == draft.ID }) {
			continue
		}
		var decided bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM gitlab_decisions WHERE proposal_id=$1)`, draft.ID).Scan(&decided); err != nil {
			return 0, err
		}
		if !decided {
			created++
		}
	}
	return created, tx.Commit()
}

type Page struct {
	Stats
	Configured       bool
	Status, Schedule string
	Sources          []string
	LastRun          time.Time
	Items            []Report
	More             bool
	CursorTime       time.Time
	CursorID         string
}

func (s *Service) List(ctx context.Context, ws, p string, first int, before *time.Time, id string) (Page, error) {
	page := Page{Status: "idle", Sources: []string{}}
	if !s.allowed(ctx, ws, p) {
		return page, nil
	}
	page.Configured = true
	page.Sources = s.cfg.Projects[p]
	if s.cfg.At != "" {
		page.Schedule = s.cfg.At + " UTC"
	}
	scope := s.scope(p)
	err := s.db.QueryRowContext(ctx, `SELECT status,started_at,checked,failed,created,warning FROM gitlab_runs WHERE workspace=$1 AND project_id=$2 AND scope=$3`, ws, p, scope).
		Scan(&page.Status, &page.LastRun, &page.Checked, &page.Failed, &page.Created, &page.Warning)
	if errors.Is(err, sql.ErrNoRows) {
		return page, nil
	}
	if err != nil {
		return Page{}, err
	}
	if page.Status == "running" {
		s.mu.Lock()
		if !s.running[p] {
			page.Status = "failed"
			page.Warning = "storage"
		}
		s.mu.Unlock()
	}
	rows, err := s.db.QueryContext(ctx, `SELECT report,checked_at FROM gitlab_reviews WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND current
 AND ($4::timestamptz IS NULL OR (checked_at,id)<($4,$5)) ORDER BY checked_at DESC,id DESC LIMIT $6`, ws, p, scope, before, id, first+1)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	var ids []string
	var reports []Report
	for rows.Next() {
		if len(reports) == first {
			page.More = true
			break
		}
		var raw []byte
		var checked time.Time
		if err = rows.Scan(&raw, &checked); err != nil {
			return Page{}, err
		}
		var r Report
		if err = json.Unmarshal(raw, &r); err != nil {
			return Page{}, err
		}
		r.CheckedAt = checked
		page.CursorTime, page.CursorID = checked, r.ID
		reports = append(reports, r)
		for _, draft := range r.Proposals {
			ids = append(ids, draft.ID)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return Page{}, err
	}
	if len(ids) > 0 {
		if err = s.decisions(ctx, reports, ids); err != nil {
			return Page{}, err
		}
	}
	// Recheck the issue, discussion visibility and binding even on cache hits.
	// Limit concurrent GitLab requests and advance past inaccessible rows.
	if len(reports) == 0 {
		return page, nil
	}
	rules, err := s.baseline(ctx, p)
	if err != nil {
		return Page{}, err
	}
	version := hash(rules)
	allowed := make([]bool, len(reports))
	var group sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, r := range reports {
		if r.BaselineHash != version {
			continue
		}
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			issue, err := s.get(ctx, p, r.Issue)
			allowed[i] = err == nil && hash(input(issue)) == r.SourceHash
		})
	}
	group.Wait()
	for i, ok := range allowed {
		if ok {
			page.Items = append(page.Items, reports[i])
		} else if page.Warning == "" {
			page.Warning = "outdated"
		}
	}
	return page, ctx.Err()
}

func (s *Service) decisions(ctx context.Context, reports []Report, ids []string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT proposal_id,status,requirement_id,accepted_text FROM gitlab_decisions WHERE proposal_id=ANY($1::text[])`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[string]*Proposal{}
	for _, r := range reports {
		for i := range r.Proposals {
			d := &r.Proposals[i]
			byID[d.ID] = d
		}
	}
	for rows.Next() {
		var id, status, target, text string
		if err := rows.Scan(&id, &status, &target, &text); err != nil {
			return err
		}
		d := byID[id]
		d.Status = status
		if target != "" {
			d.RequirementID = target
		}
		if status == "accepted" {
			d.Text = text
		}
	}
	return rows.Err()
}

type Decision struct{ ReviewID, ProposalID, Action, Text, RequirementID string }

func (s *Service) Decide(ctx context.Context, ws, p string, d Decision) (string, []project.FieldError, error) {
	if !s.allowed(ctx, ws, p) {
		return "unavailable", nil, nil
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT report FROM gitlab_reviews WHERE id=$1 AND workspace=$2 AND project_id=$3 AND scope=$4 AND current`, d.ReviewID, ws, p, s.scope(p)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "conflict", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var r Report
	if err = json.Unmarshal(raw, &r); err != nil {
		return "", nil, err
	}
	if !slices.ContainsFunc(r.Proposals, func(item Proposal) bool { return item.ID == d.ProposalID }) {
		return "invalid", nil, nil
	}
	issue, err := s.get(ctx, p, r.Issue)
	if err != nil {
		return "unavailable", nil, nil
	}
	rules, err := s.baseline(ctx, p)
	if err != nil {
		return "", nil, err
	}
	if hash(rules) != r.BaselineHash || hash(input(issue)) != r.SourceHash {
		return "conflict", nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil {
		return "", nil, err
	}
	var current bool
	if err = tx.QueryRowContext(ctx, `SELECT current FROM gitlab_reviews WHERE id=$1 FOR UPDATE`, d.ReviewID).Scan(&current); err != nil {
		return "", nil, err
	}
	if !current {
		return "conflict", nil, nil
	}
	var status, target, text string
	switch d.Action {
	case "accept":
		value, errs := requirement.Validate(d.Text)
		if len(errs) != 0 {
			return "invalid", errs, nil
		}
		status, target, text = "accepted", requirement.NewID(), value
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err = tx.ExecContext(ctx, `INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at) VALUES($1,$2,$3,$4,1,$5,$5)`, target, ws, p, text, now)
		if err != nil {
			return "", nil, err
		}
	case "link":
		status, target = "linked", d.RequirementID
		var id string
		err = tx.QueryRowContext(ctx, `SELECT id FROM active_requirements WHERE workspace=$1 AND project_id=$2 AND id=$3 FOR SHARE`, ws, p, target).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "invalid", nil, nil
		}
		if err != nil {
			return "", nil, err
		}
	case "reject":
		status = "rejected"
	default:
		return "invalid", nil, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO gitlab_decisions(proposal_id,review_id,status,requirement_id,accepted_text) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, d.ProposalID, r.ID, status, target, text)
	if err != nil {
		return "", nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "conflict", nil, nil
	}
	if _, err = tx.ExecContext(ctx, `UPDATE gitlab_reviews SET current=current WHERE id=$1`, r.ID); err != nil {
		return "", nil, err
	}
	return "ok", nil, tx.Commit()
}
