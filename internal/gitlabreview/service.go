// Package gitlabreview coordinates GitLab scans and explicit review decisions. A project binding is an explicit grant, never inferred from token scope.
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/VolkovDani/project-creator/contracts"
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
	Writer   Writer

	Model Model
	At    string
}

type Service struct {
	cfg   Config
	db    *sql.DB
	owner string
	ttl   time.Duration
	*runtimeState
	admin   bool
	sources []string
	access  map[string]Binding
	members map[string]string
	connect bool
}

type runtimeState struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	mu         sync.Mutex
	running    map[string]bool
	publishing map[string]int
	// Serialize model work across bindings on the same local device.
	slot chan struct{}
}

func New(db *sql.DB, owner string, cfg *Config, ttl time.Duration) *Service {
	if cfg == nil || owner == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{cfg: *cfg, db: db, owner: owner, ttl: ttl, runtimeState: &runtimeState{ctx: ctx, cancel: cancel, running: map[string]bool{}, publishing: map[string]int{}, slot: make(chan struct{}, 1)}}
}

func hash(v ...any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Service) scope(project string) string {
	return hash(s.owner, project, s.cfg.Origin, s.cfg.Projects[project])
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
	projects := map[string]bool{}
	for p := range s.cfg.Projects {
		projects[p] = true
	}
	rows, err := s.db.QueryContext(s.ctx, `SELECT DISTINCT project_id FROM gitlab_sources WHERE workspace=$1 AND origin=$2 AND enabled`, s.owner, s.cfg.Origin)
	if err == nil {
		for rows.Next() {
			var p string
			if rows.Scan(&p) == nil {
				projects[p] = true
			}
		}
		rows.Close()
	}
	for p := range projects {
		s.run(s.ctx, s.owner, p, nil, day)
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
	if issue == "" {
		return s.RunSelected(ctx, ws, p, nil)
	}
	return s.RunSelected(ctx, ws, p, []string{issue})
}

func (s *Service) RunSelected(ctx context.Context, ws, p string, issues []string) string {
	return s.run(ctx, ws, p, issues, "")
}

func (s *Service) run(ctx context.Context, ws, p string, issues []string, day string) string {
	if s == nil {
		return "unavailable"
	}
	if len(issues) > contracts.GitLabSelectionMax() {
		return "invalid"
	}
	keys := slices.Clone(issues)
	for _, key := range keys {
		if _, _, ok := parseIssue(key); !ok {
			return "invalid"
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	s.mu.Lock()
	defer s.mu.Unlock()
	s, err := s.authorized(ctx, ws, p)
	if err != nil || !s.admin || len(s.sources) == 0 {
		return "unavailable"
	}
	if s.ctx.Err() != nil || s.running[p] || s.publishing[p] > 0 {
		return "busy"
	}
	scope := s.scope(p)
	var started time.Time
	err = s.db.QueryRowContext(ctx, `INSERT INTO gitlab_runs(workspace,project_id,scope,status,scheduled_day)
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
		stats := s.scan(call, p, keys, started)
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

func (s *Service) scan(ctx context.Context, p string, only []string, started time.Time) Stats {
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
		issue, err := s.filterComments(ctx, issue)
		if err != nil {
			return err
		}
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
	if len(only) > 0 {
		for _, key := range only {
			issue, _, err := s.read(ctx, key, false)
			if err != nil || visit(issue) != nil {
				stats.Failed++
				stats.Warning = "source"
			}
		}
		return stats
	}
	for _, source := range s.sources {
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
	issue, _, err := s.read(ctx, key, false)
	if err != nil {
		return issue, err
	}
	return s.filterComments(ctx, issue)
}

// read checks membership on every path. A read-only binding can never
// authorize a decision, even for an issue with the same IID in another project.
func (s *Service) read(ctx context.Context, key string, edit bool) (gitlabreader.Issue, bool, error) {
	project, iid, ok := parseIssue(key)
	if !ok {
		return gitlabreader.Issue{}, false, errUnavailable
	}
	for _, source := range s.sources {
		allowed := s.admin || s.access[source].Access == "review"
		if edit && !allowed {
			continue
		}
		if !strings.HasPrefix(source, "epic:") && source != strconv.FormatInt(project, 10) {
			continue
		}
		issue, err := s.cfg.Reader.Get(ctx, source, project, iid)
		if err == nil && issue.ProjectID == project && issue.IID == iid {
			return issue, allowed, nil
		}
	}
	return gitlabreader.Issue{}, false, errUnavailable
}
