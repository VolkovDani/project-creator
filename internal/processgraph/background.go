package processgraph

import (
	"context"
	"crypto/rand"
	"sync"
	"time"

	"github.com/VolkovDani/project-creator/internal/infermeta"
)

type projectScope struct {
	workspace, project string
}

type backgroundRun struct {
	cancel      context.CancelFunc
	target      Target
	snapshotKey string
	result      RunResult
	finishedAt  time.Time
	persisted   bool
}

// BackgroundRuns drives a project's latest run independently of HTTP requests.
// Its progress snapshots share a bounded in-memory registry with active runs.
type BackgroundRuns struct {
	engine runEngine
	cache  CompletedCache
	ctx    context.Context
	cancel context.CancelFunc

	mu               sync.Mutex
	latest           map[projectScope]*backgroundRun
	progressWatchers map[string]map[chan struct{}]struct{}
	work             sync.WaitGroup
}

func NewBackgroundRuns(g Generator) *BackgroundRuns {
	return NewCachedBackgroundRuns(g, nil)
}

func NewCachedBackgroundRuns(g Generator, cache CompletedCache) *BackgroundRuns {
	ctx, cancel := context.WithCancel(context.Background())
	return &BackgroundRuns{
		engine: newRunEngine(g), cache: cache, ctx: ctx, cancel: cancel,
		latest:           make(map[projectScope]*backgroundRun),
		progressWatchers: make(map[string]map[chan struct{}]struct{}),
	}
}

func (s *BackgroundRuns) Close() {
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.work.Wait()
}

func (s *BackgroundRuns) Start(ctx context.Context, target Target, req Request, snapshotKey string, partial bool,
	check func(context.Context, Target) (string, error),
) (RunResult, error) {
	return s.StartGuarded(ctx, target, req, snapshotKey, partial, check, nil)
}

// StartGuarded joins a background run to the project's lifetime, independent
// of the HTTP request. The caller supplies the durable archive check.
func (s *BackgroundRuns) StartGuarded(ctx context.Context, target Target, req Request, snapshotKey string, partial bool,
	check func(context.Context, Target) (string, error), guard func(context.Context) (context.Context, context.CancelFunc, bool),
) (RunResult, error) {
	scope := projectScope{target.Workspace, target.Project}
	if existing, err := s.reuse(ctx, scope, target, snapshotKey); err != nil || existing.Status != "" {
		return existing, err
	}

	var run *graphRun
	var err error
	if s.engine.planner == nil {
		run, err = s.engine.prepare(ctx, target, req, snapshotKey, partial)
	} else {
		run, err = s.engine.newRun(target, req, snapshotKey, partial)
	}
	if err != nil {
		return RunResult{}, err
	}
	result := run.result()
	if result.Run == nil {
		return result, nil
	}
	if err := ctx.Err(); err != nil {
		return RunResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.active(scope); current.Status != "" {
		return current, nil
	}
	if s.latest[scope] == nil && len(s.latest) >= maxStoredRuns && !s.evictCompleted() {
		return RunResult{Status: "unavailable"}, nil
	}
	entry := &backgroundRun{target: target, snapshotKey: snapshotKey}
	if err := s.save(ctx, entry, result); err != nil {
		return RunResult{}, err
	}
	s.installResult(entry, result)
	s.latest[scope] = entry
	if result.Status == "ready" || result.Status == "planning" {
		var call context.Context
		var cancel context.CancelFunc
		if guard == nil {
			call, cancel = context.WithCancel(s.ctx)
		} else {
			var ok bool
			call, cancel, ok = guard(s.ctx)
			if !ok {
				delete(s.latest, scope)
				return RunResult{Status: "unavailable"}, nil
			}
		}
		entry.cancel = cancel
		s.work.Go(func() { defer cancel(); s.execute(call, run, entry, check) })
	} else {
		entry.finishedAt = time.Now()
	}
	s.notifyProgress(scope.workspace)
	return result, nil
}

func (s *BackgroundRuns) reuse(ctx context.Context, scope projectScope, target Target, snapshotKey string) (RunResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.active(scope); current.Status != "" {
		return current, nil
	}
	if s.cache == nil {
		return RunResult{}, nil
	}
	if s.latest[scope] == nil && len(s.latest) >= maxStoredRuns && !s.evictCompleted() {
		return RunResult{Status: "unavailable"}, nil
	}
	result, err := s.cache.Reuse(ctx, target, snapshotKey, rand.Text())
	if err != nil || result.Run == nil {
		return result, err
	}
	entry := &backgroundRun{target: target, snapshotKey: snapshotKey, finishedAt: time.Now()}
	s.installResult(entry, result)
	s.latest[scope] = entry
	s.notifyProgress(scope.workspace)
	return result, nil
}

// active is called with s.mu held.
func (s *BackgroundRuns) active(scope projectScope) RunResult {
	if s.ctx.Err() != nil {
		return RunResult{Status: "unavailable"}
	}
	if entry := s.latest[scope]; entry != nil && entry.finishedAt.IsZero() {
		return entry.result
	}
	return RunResult{}
}

func (s *BackgroundRuns) Latest(ctx context.Context, workspace, project string,
	check func(context.Context, Target) (string, error),
) (RunResult, error) {
	s.mu.Lock()
	scope := projectScope{workspace, project}
	entry := s.latest[scope]
	var current CachedRun
	if entry != nil {
		current = CachedRun{Target: entry.target, SnapshotKey: entry.snapshotKey, Result: entry.result}
	}
	readCache := s.cache != nil && (entry == nil || entry.persisted)
	s.mu.Unlock()
	if readCache {
		var err error
		current, err = s.cache.Latest(ctx, workspace, project)
		if err != nil {
			return RunResult{}, err
		}
		if current.Result.Run == nil && entry != nil {
			s.mu.Lock()
			if s.latest[scope] == entry {
				delete(s.latest, scope)
			}
			s.mu.Unlock()
		}
	}

	result := current.Result
	if result.Draft != nil {
		key, err := check(ctx, current.Target)
		if err != nil {
			return RunResult{}, err
		}
		if key != current.SnapshotKey {
			progress := *result.Run
			progress.Revision++
			result = RunResult{Status: "stale", Run: &progress}

			s.mu.Lock()
			if entry != nil && s.latest[scope] == entry && entry.result.Status == "suggested" && entry.result.Run.ID == progress.ID {
				entry.result = result
				s.notifyProgress(workspace)
			}
			s.mu.Unlock()
		}
	}
	return result, nil
}

func (s *BackgroundRuns) execute(ctx context.Context, run *graphRun, entry *backgroundRun, check func(context.Context, Target) (string, error)) {
	if run.status == "planning" {
		err := s.plan(ctx, run, check)
		s.publish(ctx, run, entry, err)
	}
	for run.status == "ready" {
		err := run.check(ctx, check)
		if err == nil && run.status == "ready" {
			err = s.engine.advance(ctx, run, check)
		}
		s.publish(ctx, run, entry, err)
	}
}

func (s *BackgroundRuns) plan(ctx context.Context, run *graphRun, check func(context.Context, Target) (string, error)) error {
	if err := run.check(ctx, check); err != nil || run.status == "stale" {
		return err
	}
	plan, err := s.engine.plan(run.group.Context(ctx, infermeta.ProcessGraph), run.original)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if checkErr := run.check(ctx, check); checkErr != nil || run.status == "stale" {
		return checkErr
	}
	if err != nil {
		return err
	}
	run.progress.Revision++
	run.applyPlan(plan)
	return nil
}

func (s *BackgroundRuns) publish(ctx context.Context, run *graphRun, entry *backgroundRun, err error) {
	if err == nil {
		err = s.save(ctx, entry, run.result())
	}
	if err != nil {
		run.status = "unavailable"
		run.progress.Revision++
		run.clearWork()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.installResult(entry, run.result())
	if run.status != "ready" {
		entry.finishedAt = time.Now()
	}
	s.notifyProgress(entry.target.Workspace)
}

func (s *BackgroundRuns) save(ctx context.Context, entry *backgroundRun, result RunResult) error {
	if s.cache == nil || result.Draft == nil {
		return nil
	}
	return s.cache.Save(ctx, CachedRun{Target: entry.target, SnapshotKey: entry.snapshotKey, Result: result})
}

func (s *BackgroundRuns) installResult(entry *backgroundRun, result RunResult) {
	entry.persisted = s.cache != nil && result.Draft != nil
	if entry.persisted {
		result.Draft = nil
	}
	entry.result = result
}
func (s *BackgroundRuns) evictCompleted() bool {
	var oldestScope projectScope
	var oldest *backgroundRun
	for scope, entry := range s.latest {
		if !entry.finishedAt.IsZero() && (oldest == nil || entry.finishedAt.Before(oldest.finishedAt)) {
			oldestScope = scope
			oldest = entry
		}
	}
	if oldest == nil {
		return false
	}
	delete(s.latest, oldestScope)
	return true
}
