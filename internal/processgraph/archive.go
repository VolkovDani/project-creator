package processgraph

import "time"

func (s *BackgroundRuns) Active(workspace, project string) int32 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.latest[projectScope{workspace, project}]; run != nil && run.finishedAt.IsZero() {
		return 1
	}
	return 0
}

func (s *BackgroundRuns) CancelProject(workspace, project string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	scope := projectScope{workspace, project}
	if run := s.latest[scope]; run != nil && run.finishedAt.IsZero() {
		run.cancel()
		delete(s.latest, scope)
		s.notifyProgress(workspace)
	}
}

func (s *RunStore) Pending(workspace, project string) int32 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var pending int32
	for _, run := range s.runs {
		if run.target.Workspace == workspace && run.target.Project == project && !run.complete && (run.users > 0 || time.Since(run.lastUsed) < runIdleLimit) {
			pending++
		}
	}
	return pending
}

// Discard pending batches, retaining completed drafts. A concurrent Advance
// gets a cancelled context even if the project is immediately restored.
func (s *RunStore) CancelProject(workspace, project string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, run := range s.runs {
		if run.target.Workspace == workspace && run.target.Project == project && !run.complete {
			run.cancel()
			delete(s.runs, id)
		}
	}
}
