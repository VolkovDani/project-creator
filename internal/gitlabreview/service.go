// Package gitlabreview coordinates read-only GitLab scans for the installation
// owner. A project binding is an explicit grant, never inferred from token scope.
package gitlabreview

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/joblease"
)

type Reader interface {
	List(context.Context, string, func(gitlabreader.Issue) error) error
	Get(context.Context, string, int64, int64) (gitlabreader.Issue, error)
}
type Model interface {
	GitLabProfile() string
	AnalyzeGitLab(context.Context, analysis.GitLabInput) (analysis.GitLabResult, error)
}
type Config struct {
	Origin   string
	Projects map[string][]string
	Reader   Reader
	Model    Model
	At       string
}

type Service struct {
	cfg     Config
	db      *sql.DB
	owner   string
	ttl     time.Duration
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	running map[string]bool
	// Serialize model work across bindings on the same local device.
	slot chan struct{}
}

func New(db *sql.DB, owner string, cfg *Config, ttl time.Duration) *Service {
	if cfg == nil || owner == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{cfg: *cfg, db: db, owner: owner, ttl: ttl, ctx: ctx, cancel: cancel, running: map[string]bool{}, slot: make(chan struct{}, 1)}
}

func hash(v ...any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Service) scope(project string) string {
	return hash(s.owner, project, s.cfg.Origin, s.cfg.Projects[project])
}

func (s *Service) allowed(ctx context.Context, ws, p string) bool {
	if s == nil || ws != s.owner || len(s.cfg.Projects[p]) == 0 {
		return false
	}
	var exists bool
	return s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM projects WHERE workspace=$1 AND id=$2)`, ws, p).Scan(&exists) == nil && exists
}

func (s *Service) Start() {
	if s == nil {
		return
	}
	s.wg.Go(func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			s.tick(time.Now())
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *Service) tick(now time.Time) {
	if s.cfg.At == "" {
		return
	}
	day := scheduledDay(now, s.cfg.At)
	if day == "" {
		return
	}
	for p := range s.cfg.Projects {
		s.run(s.ctx, s.owner, p, "", day)
	}
}

func scheduledDay(now time.Time, at string) string {
	utc := now.UTC()
	if utc.Format("15:04") == at {
		return utc.Format(time.DateOnly)
	}
	return ""
}

func parseIssue(key string) (int64, int64, bool) {
	left, right, _ := strings.Cut(key, "#")
	project, _ := strconv.ParseInt(left, 10, 64)
	iid, _ := strconv.ParseInt(right, 10, 64)
	return project, iid, project > 0 && iid > 0 && key == fmt.Sprintf("%d#%d", project, iid)
}

func (s *Service) Run(ctx context.Context, ws, p, issue string) string {
	return s.run(ctx, ws, p, issue, "")
}

func (s *Service) run(ctx context.Context, ws, p, issue, day string) string {
	if !s.allowed(ctx, ws, p) {
		return "unavailable"
	}
	if _, _, ok := parseIssue(issue); issue != "" && !ok {
		return "invalid"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.running[p] {
		return "busy"
	}
	scope := s.scope(p)
	var started time.Time
	err := s.db.QueryRowContext(ctx, `INSERT INTO gitlab_runs(workspace,project_id,scope,status,scheduled_day)
 VALUES($1,$2,$3,'running',$4) ON CONFLICT(workspace,project_id,scope) DO UPDATE
 SET status='running',warning='',started_at=clock_timestamp(),checked=0,failed=0,created=0,
 scheduled_day=coalesce(nullif($4,''),gitlab_runs.scheduled_day)
 WHERE $4='' OR gitlab_runs.scheduled_day<>$4 RETURNING started_at`, ws, p, scope, day).Scan(&started)
	if errors.Is(err, sql.ErrNoRows) {
		return "busy"
	}
	if err != nil {
		return "unavailable"
	}
	s.running[p] = true
	s.wg.Go(func() {
		defer func() { s.mu.Lock(); delete(s.running, p); s.mu.Unlock() }()
		call, cancel := joblease.Watch(s.ctx, func(ctx context.Context) bool {
			var active bool
			err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM gitlab_runs WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND started_at=$4 AND status='running')`, ws, p, scope, started).Scan(&active)
			return err == nil && active
		})
		defer cancel()
		select {
		case s.slot <- struct{}{}:
			defer func() { <-s.slot }()
		case <-call.Done():
			return
		}
		stats := s.scan(call, p, issue, started)
		if call.Err() != nil {
			return
		}
		status := "completed"
		if stats.Failed > 0 {
			status = "partial"
			if stats.Checked == 0 {
				status = "failed"
			}
		}
		_, err := s.db.ExecContext(s.ctx, `UPDATE gitlab_runs SET status=$4,checked=$5,failed=$6,created=$7,warning=$8 WHERE workspace=$1 AND project_id=$2 AND scope=$3 AND started_at=$9 AND status='running'`, ws, p, scope, status, stats.Checked, stats.Failed, stats.Created, stats.Warning, started)
		if err != nil && s.ctx.Err() == nil {
			log.Print("cannot save GitLab scan status")
		}
	})
	return "started"
}

type Stats struct {
	Checked, Failed, Created int32
	Warning                  string
}

func (s *Service) scan(ctx context.Context, p, only string, started time.Time) Stats {
	rules, err := s.baseline(ctx, p)
	if err != nil {
		return Stats{Failed: 1, Warning: "storage"}
	}
	var stats Stats
	seen := map[string]bool{}
	visit := func(issue gitlabreader.Issue) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := fmt.Sprintf("%d#%d", issue.ProjectID, issue.IID)
		if seen[key] {
			return nil
		}
		seen[key] = true
		n, err := s.analyze(ctx, p, key, issue, rules, started)
		if err != nil {
			stats.Failed++
			stats.Warning = "storage"
			if errors.Is(err, errAnalysis) {
				stats.Warning = "analysis"
			}
		} else {
			stats.Checked++
			stats.Created += n
		}
		return nil
	}
	if only != "" {
		issue, err := s.get(ctx, p, only)
		if err != nil || visit(issue) != nil {
			return Stats{Failed: 1, Warning: "source"}
		}
		return stats
	}
	for _, source := range s.cfg.Projects[p] {
		if ctx.Err() != nil {
			break
		}
		if err := s.cfg.Reader.List(ctx, source, visit); err != nil {
			stats.Failed++
			stats.Warning = "source"
		}
	}
	return stats
}

func (s *Service) get(ctx context.Context, p, key string) (gitlabreader.Issue, error) {
	project, iid, _ := parseIssue(key)
	for _, source := range s.cfg.Projects[p] {
		issue, err := s.cfg.Reader.Get(ctx, source, project, iid)
		if err == nil {
			return issue, nil
		}
	}
	return gitlabreader.Issue{}, errors.New("GitLab issue unavailable")
}
