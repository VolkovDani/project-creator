// Package projectaccess defines permissions for trusted, workspace-scoped users.
package projectaccess

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

const UserIDHeader = "X-User-ID"

var userIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,127}$`)

type Entry struct {
	Workspace  string   `json:"workspace"`
	UserID     string   `json:"userId"`
	Role       string   `json:"role"`
	ProjectIDs []string `json:"projectIds"`
}

type Policy struct {
	users map[string]map[string]Principal
}

type Principal struct {
	restricted bool
	projects   []string
	scope      string
}

func Parse(source io.Reader) (*Policy, error) {
	decoder := json.NewDecoder(source)
	decoder.DisallowUnknownFields()
	var entries []Entry
	if err := decoder.Decode(&entries); err != nil || entries == nil {
		return nil, errors.New("expected an array of access entries")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("unexpected data after access entries")
	}
	return New(entries)
}

func New(entries []Entry) (*Policy, error) {
	policy := &Policy{users: make(map[string]map[string]Principal)}
	for index, entry := range entries {
		if entry.Workspace == "" || strings.TrimSpace(entry.Workspace) != entry.Workspace || !userIDPattern.MatchString(entry.UserID) {
			return nil, fmt.Errorf("invalid workspace or user identity in access entry %d", index+1)
		}
		if entry.Role != "viewer" && (entry.Role != "admin" || len(entry.ProjectIDs) > 0) {
			return nil, fmt.Errorf("invalid role or admin project list in access entry %d", index+1)
		}
		users := policy.users[entry.Workspace]
		if users == nil {
			users = make(map[string]Principal)
			policy.users[entry.Workspace] = users
		}
		if _, exists := users[entry.UserID]; exists {
			return nil, fmt.Errorf("duplicate user in access entry %d", index+1)
		}
		restricted := entry.Role == "viewer"
		var projects []string
		if restricted {
			projects = append([]string{}, entry.ProjectIDs...)
			slices.Sort(projects)
			for i, id := range projects {
				if id == "" || (i > 0 && projects[i-1] == id) {
					return nil, fmt.Errorf("invalid or duplicate project ID in access entry %d", index+1)
				}
			}
		}
		entry.ProjectIDs = projects
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		users[entry.UserID] = Principal{
			restricted: restricted,
			projects:   projects,
			scope:      fmt.Sprintf("%x", sha256.Sum256(encoded)),
		}
	}
	return policy, nil
}

func (p *Policy) Lookup(workspace, userID string) (Principal, bool) {
	principal, ok := p.users[workspace][userID]
	return principal, ok
}

func (p Principal) Allows(projectID string) bool {
	if !p.restricted {
		return true
	}
	_, allowed := slices.BinarySearch(p.projects, projectID)
	return allowed
}

func (p Principal) Restricted() bool { return p.restricted }

// ProjectIDs returns nil for full workspace access and an empty slice for a
// viewer without grants. PostgreSQL list queries use that distinction.
func (p Principal) ProjectIDs() []string { return slices.Clone(p.projects) }

func (p Principal) CursorScope(workspace string) string {
	if p.scope == "" {
		return workspace
	}
	return workspace + "\x00" + p.scope
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

func FromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}
