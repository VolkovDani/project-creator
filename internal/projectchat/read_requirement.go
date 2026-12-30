package projectchat

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
)

// Evidence retains the exact source observation. Bounds are optional for
// sources that do not use text offsets.
type Evidence struct {
	Status EvidenceStatus `json:"-"`
	Ref    Ref            `json:"ref"`
	Quote  string         `json:"quote"`
	Start  *int           `json:"start,omitempty"`
	End    *int           `json:"end,omitempty"`
}

func cloneEvidence(e Evidence) Evidence {
	if e.Start != nil {
		v := *e.Start
		e.Start = &v
	}
	if e.End != nil {
		v := *e.End
		e.End = &v
	}
	return e
}

// RunEvidence belongs to one assistant run and is never shared between runs.
type RunEvidence struct {
	mu      sync.Mutex
	scope   *Scope
	byID    map[string]Evidence
	byValue map[string]string
}

func NewRunEvidence() *RunEvidence {
	return &RunEvidence{byID: map[string]Evidence{}, byValue: map[string]string{}}
}

func (r *RunEvidence) register(scope Scope, e Evidence) (string, error) {
	if r == nil {
		return "", rag.ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.scope != nil && *r.scope != scope {
		return "", projectaccess.ErrScopeChanged
	}
	if r.scope == nil {
		c := scope
		r.scope = &c
	}
	if r.byID == nil {
		r.byID = map[string]Evidence{}
		r.byValue = map[string]string{}
	}
	raw, _ := json.Marshal(e)
	if id, ok := r.byValue[string(raw)]; ok {
		return id, nil
	}
	id := "E" + rand.Text()
	r.byID[id] = cloneEvidence(e)
	r.byValue[string(raw)] = id
	return id, nil
}

func (r *RunEvidence) Snapshot() map[string]Evidence {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Evidence, len(r.byID))
	for id, e := range r.byID {
		out[id] = cloneEvidence(e)
	}
	return out
}

// ReadRequirement reads only the current active version in an authorized
// snapshot. The range is bounded to the same size as a RAG chunk.
func (s *Sources) ReadRequirement(ctx context.Context, scope Scope, id string, start, end int) (Evidence, error) {
	if id == "" {
		return Evidence{}, projectaccess.ErrUnavailable
	}
	actor := projectaccess.ActorFromContext(ctx)
	source := projectaccess.Source{Kind: projectaccess.RequirementSource, ID: id}
	var excerpt Excerpt
	err := s.textGate.Read(ctx, actor, scope.ProjectID, source, func(ctx context.Context, tx *sql.Tx, current Scope) error {
		if current != scope {
			return projectaccess.ErrScopeChanged
		}
		var hit rag.Hit
		err := tx.QueryRowContext(ctx, `SELECT id,project_id,text,version FROM active_requirements
			WHERE workspace=$1 AND project_id=$2 AND id=$3`, current.Workspace, current.ProjectID, id).
			Scan(&hit.RequirementID, &hit.ProjectID, &hit.SourceText, &hit.Version)
		if errors.Is(err, sql.ErrNoRows) {
			return projectaccess.ErrUnavailable
		}
		if err != nil {
			return err
		}
		if !utf8.ValidString(hit.SourceText) || start < 0 || end <= start || end-start > rag.MaxChunkRunes {
			return rag.ErrInvalid
		}
		runes := []rune(hit.SourceText)
		if end > len(runes) {
			return rag.ErrInvalid
		}
		hit.Start, hit.End, hit.Text = start, end, string(runes[start:end])
		var ok bool
		excerpt, ok = checkedExcerpt(current.ProjectID, hit)
		if !ok {
			return rag.ErrInvalid
		}
		return nil
	})
	if err != nil {
		return Evidence{}, searchError(ctx, err)
	}
	if err = s.textGate.Recheck(ctx, actor, scope, source); err != nil {
		return Evidence{}, searchError(ctx, err)
	}
	return Evidence{Status: EvidenceCurrent, Ref: excerpt.Ref, Quote: excerpt.Quote, Start: &excerpt.Start, End: &excerpt.End}, nil
}

// ReadRequirementForRun registers only a successful, authorized observation.
func (s *Sources) ReadRequirementForRun(ctx context.Context, scope Scope, run *RunEvidence, id string, start, end int) (string, Evidence, error) {
	if run == nil {
		return "", Evidence{}, rag.ErrInvalid
	}
	e, err := s.ReadRequirement(ctx, scope, id, start, end)
	if err != nil {
		return "", Evidence{}, err
	}
	if err = ctx.Err(); err != nil {
		return "", Evidence{}, err
	}
	key, err := run.register(scope, e)
	if err != nil {
		return "", Evidence{}, err
	}
	return key, e, nil
}
