package projectchat

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
)

type Scope = projectaccess.Scope

type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
	Partial    bool    `json:"partial"`
}

var ErrSearchUnavailable = errors.New("semantic search unavailable")

type searchReader interface {
	ScopedEmbeddingProfile(context.Context, string, string) (string, error)
	Search(context.Context, string, string, string, int) ([]rag.Hit, error)
	Summary(context.Context, string, string) (rag.Progress, error)
}

type searchAccess interface {
	authorize(context.Context, Scope) error
	verify(context.Context, Scope, string, []rag.Hit) ([]bool, error)
}

type Sources struct {
	textPageSize int
	textGate     *projectaccess.Gate
	access       searchAccess
	rag          searchReader
}

// NewSources uses the same retrieval service as ordinary requirement search.
func NewSources(gate *projectaccess.Gate, reader searchReader) *Sources {
	return &Sources{access: gateAccess{gate}, rag: reader, textGate: gate}
}

type gateAccess struct{ gate *projectaccess.Gate }

func (a gateAccess) authorize(ctx context.Context, scope Scope) error {
	current, err := a.gate.Authorize(ctx, projectaccess.ActorFromContext(ctx), scope.ProjectID,
		projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		return err
	}
	if current != scope {
		return projectaccess.ErrScopeChanged
	}
	return nil
}

// verify reads current source text and versions in one authorized snapshot.
// Search hits are never used as a substitute for the current source.
func (a gateAccess) verify(ctx context.Context, scope Scope, profile string, hits []rag.Hit) ([]bool, error) {
	valid := make([]bool, len(hits))
	err := a.gate.Read(ctx, projectaccess.ActorFromContext(ctx), scope.ProjectID,
		projectaccess.Source{Kind: projectaccess.RequirementSource},
		func(ctx context.Context, tx *sql.Tx, current Scope) error {
			if current != scope {
				return projectaccess.ErrScopeChanged
			}
			var active string
			err := tx.QueryRowContext(ctx, "SELECT profile FROM embedding_profiles WHERE workspace=$1", scope.Workspace).Scan(&active)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && active != profile {
				return rag.ErrInactiveProfile
			}
			for i, hit := range hits {
				if hit.ProjectID != scope.ProjectID || hit.RequirementID == "" || hit.Version < 1 {
					continue
				}
				var text string
				var version int
				err := tx.QueryRowContext(ctx, `SELECT text,version FROM active_requirements
					WHERE workspace=$1 AND project_id=$2 AND id=$3`,
					scope.Workspace, scope.ProjectID, hit.RequirementID).Scan(&text, &version)
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				if err != nil {
					return err
				}
				valid[i] = version == hit.Version && text == hit.SourceText
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return valid, nil
}

func searchError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, known := range []error{
		context.Canceled, context.DeadlineExceeded, projectaccess.ErrUnavailable,
		projectaccess.ErrScopeChanged, rag.ErrInvalid, rag.ErrNotConfigured,
		rag.ErrInactiveProfile, rag.ErrBusy,
	} {
		if errors.Is(err, known) {
			return known
		}
	}
	if errors.Is(err, rag.ErrNotFound) {
		return projectaccess.ErrUnavailable
	}
	return ErrSearchUnavailable
}

type SemanticSearchInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

func validSearch(query string, limit int) bool {
	return utf8.ValidString(query) && utf8.RuneCountInString(query) <= 2000 &&
		strings.TrimSpace(query) != "" && limit >= 1 && limit <= 20
}

// ParseSemanticSearchInput rejects fields outside the model-facing contract.
func ParseSemanticSearchInput(data []byte) (SemanticSearchInput, error) {
	var input SemanticSearchInput
	if !utf8.Valid(data) {
		return input, rag.ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return SemanticSearchInput{}, rag.ErrInvalid
	}
	seen := make(map[string]bool, 2)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return SemanticSearchInput{}, rag.ErrInvalid
		}
		seen[key] = true
		switch key {
		case "query":
			err = decoder.Decode(&input.Query)
		case "limit":
			err = decoder.Decode(&input.Limit)
		default:
			return SemanticSearchInput{}, rag.ErrInvalid
		}
		if err != nil {
			return SemanticSearchInput{}, rag.ErrInvalid
		}
	}
	last, err := decoder.Token()
	if err != nil || last != json.Delim('}') {
		return SemanticSearchInput{}, rag.ErrInvalid
	}
	if err = decoder.Decode(new(any)); err != io.EOF || !validSearch(input.Query, input.Limit) {
		return SemanticSearchInput{}, rag.ErrInvalid
	}
	return input, nil
}

// SemanticSearch returns bounded verified excerpts. Scope is supplied by the
// server and checked against the authenticated session on every boundary.
func (s *Sources) SemanticSearch(ctx context.Context, scope Scope, query string, limit int) (Page[Excerpt], error) {
	var empty Page[Excerpt]
	if !validSearch(query, limit) {
		return empty, rag.ErrInvalid
	}
	if err := s.access.authorize(ctx, scope); err != nil {
		return empty, searchError(ctx, err)
	}
	profile, err := s.rag.ScopedEmbeddingProfile(ctx, scope.Workspace, scope.ProjectID)
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if profile == "" {
		return empty, rag.ErrNotConfigured
	}
	hits, err := s.rag.Search(ctx, scope.Workspace, scope.ProjectID, query, limit)
	if err != nil {
		return empty, searchError(ctx, err)
	}
	// A broken adapter must not expand the bounded model context.
	if len(hits) > limit {
		return empty, ErrSearchUnavailable
	}
	progress, err := s.rag.Summary(ctx, scope.Workspace, scope.ProjectID)
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if progress.Configured && progress.Profile != profile {
		return empty, rag.ErrInactiveProfile
	}
	if err = s.access.authorize(ctx, scope); err != nil {
		return empty, searchError(ctx, err)
	}
	valid, err := s.access.verify(ctx, scope, profile, hits)
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if len(valid) != len(hits) {
		return empty, ErrSearchUnavailable
	}
	page := Page[Excerpt]{Items: []Excerpt{}, Partial: !progress.Configured || progress.Ready != progress.Total}
	for i, hit := range hits {
		excerpt, ok := checkedExcerpt(scope.ProjectID, hit)
		if !valid[i] || !ok {
			page.Partial = true
			continue
		}
		page.Items = append(page.Items, excerpt)
	}
	currentProfile, err := s.rag.ScopedEmbeddingProfile(ctx, scope.Workspace, scope.ProjectID)
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if currentProfile != profile {
		return empty, rag.ErrInactiveProfile
	}
	if err = s.access.authorize(ctx, scope); err != nil {
		return empty, searchError(ctx, err)
	}
	return page, nil
}

// MarshalJSON exposes only the narrow citation projection.
func (e Excerpt) MarshalJSON() ([]byte, error) {
	return json.Marshal(toExcerptDTO(e))
}
