package projectchat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/connectioncursor"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/requirementsearch"
)

const textPageSize = 40

type TextSearchInput struct {
	Query  string  `json:"query"`
	Cursor *string `json:"cursor"`
}

func validTextQuery(query string) bool {
	return utf8.ValidString(query) && strings.TrimSpace(query) != "" && utf8.RuneCountInString(strings.TrimSpace(query)) <= 2000
}

// ParseTextSearchInput accepts only the model-facing query and cursor.
func ParseTextSearchInput(data []byte) (TextSearchInput, error) {
	var input TextSearchInput
	if !utf8.Valid(data) {
		return input, rag.ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	first, err := d.Token()
	if err != nil || first != json.Delim('{') {
		return TextSearchInput{}, rag.ErrInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		token, e := d.Token()
		key, ok := token.(string)
		if e != nil || !ok || seen[key] {
			return TextSearchInput{}, rag.ErrInvalid
		}
		seen[key] = true
		switch key {
		case "query":
			err = d.Decode(&input.Query)
		case "cursor":
			err = d.Decode(&input.Cursor)
		default:
			return TextSearchInput{}, rag.ErrInvalid
		}
		if err != nil {
			return TextSearchInput{}, rag.ErrInvalid
		}
	}
	last, err := d.Token()
	if err != nil || last != json.Delim('}') {
		return TextSearchInput{}, rag.ErrInvalid
	}
	if err = d.Decode(new(any)); err != io.EOF || !validTextQuery(input.Query) {
		return TextSearchInput{}, rag.ErrInvalid
	}
	return input, nil
}

// TextSearch returns active requirement references in creation order. The
// server supplies scope; a cursor never grants access.
func (s *Sources) TextSearch(ctx context.Context, scope Scope, query string, cursor *string) (Page[Ref], error) {
	var empty Page[Ref]
	if !validTextQuery(query) {
		return empty, rag.ErrInvalid
	}
	query = strings.TrimSpace(query)
	actor := projectaccess.ActorFromContext(ctx)
	fresh, err := s.textGate.Authorize(ctx, actor, scope.ProjectID, projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if fresh != scope {
		return empty, projectaccess.ErrScopeChanged
	}
	// The shared cursor already binds workspace, project and the exact match.
	// Add a digest of the authenticated owner and rights revision.
	owner, _ := json.Marshal(struct {
		Actor    string
		Revision int64
	}{fresh.ActorID, fresh.RightsRevision})
	suffix := fmt.Sprintf("\x00chat:%x", sha256.Sum256(owner))
	active := false
	size := s.textPageSize
	if size == 0 {
		size = textPageSize
	}
	var result requirementsearch.Page
	err = s.textGate.Read(ctx, actor, fresh.ProjectID, projectaccess.Source{Kind: projectaccess.RequirementSource},
		func(ctx context.Context, tx *sql.Tx, current Scope) error {
			if current != fresh {
				return projectaccess.ErrScopeChanged
			}
			var e error
			result, e = requirementsearch.Read(ctx, tx, requirementsearch.Options{
				Workspace: fresh.Workspace, Project: fresh.ProjectID, Match: query, Archived: &active,
				First: size, After: cursor, ScopeSuffix: suffix, ValidateAnchor: true, RefsOnly: true,
			})
			return e
		})
	if errors.Is(err, connectioncursor.ErrInvalid) {
		return empty, connectioncursor.ErrInvalid
	}
	if err != nil {
		return empty, searchError(ctx, err)
	}
	current, err := s.textGate.Authorize(ctx, actor, fresh.ProjectID, projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		return empty, searchError(ctx, err)
	}
	if current != fresh {
		return empty, projectaccess.ErrScopeChanged
	}
	page := Page[Ref]{Items: make([]Ref, 0, len(result.Items))}
	for _, r := range result.Items {
		page.Items = append(page.Items, requirementRef(fresh.ProjectID, r.ID, int(r.Version), nil))
	}
	if result.HasNext && len(result.Items) > 0 {
		c := result.Items[len(result.Items)-1].Cursor
		page.NextCursor = &c
	}
	return page, nil
}
