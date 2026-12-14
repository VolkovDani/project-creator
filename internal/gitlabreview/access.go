package gitlabreview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

type Directory interface {
	Resolve(context.Context, string) (gitlabreader.Source, error)
	Browse(context.Context, string, func(gitlabreader.Issue) error) error
}

type Binding struct {
	Source, Name, URL, Access string
	Grants                    map[string]string
}

var errUnavailable = errors.New("GitLab unavailable")

// authorized constructs an immutable per-operation view. Workers share only
// scheduling state. Reading credentials never grants access to a source.
func (s *Service) authorized(ctx context.Context, ws, p string) (*Service, error) {
	if s == nil || ws != s.owner {
		return nil, errUnavailable
	}
	return s.authorizedOn(ctx, p, s.db)
}

type accessReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) authorizedOn(ctx context.Context, p string, db accessReader) (*Service, error) {
	actor, _ := projectaccess.FromContext(ctx)
	if actor.Login != "" {
		var err error
		actor, err = projectaccess.Lookup(ctx, db, s.owner, actor.Login, actor.Admins)
		if err != nil || !actor.Allows(p) {
			return nil, errUnavailable
		}
	}
	login := actor.Login
	admin := actor.CanManage(p)
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM projects WHERE workspace=$1 AND id=$2)`, s.owner, p).Scan(&exists); err != nil || !exists {
		return nil, errUnavailable
	}
	view := *s
	view.admin = admin
	view.members = nil
	view.connect = !actor.Restricted()
	if admin && login != "" {
		view.members = map[string]string{}
		rows, err := db.QueryContext(ctx, `SELECT login,role FROM project_members WHERE workspace=$1 AND project_id=$2 AND role<>'admin'`, s.owner, p)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var name, role string
			if err := rows.Scan(&name, &role); err != nil {
				return nil, err
			}
			if !slices.Contains(actor.Admins, name) {
				view.members[name] = role
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	view.access = make(map[string]Binding)
	for _, id := range s.cfg.Projects[p] {
		view.access[id] = Binding{Source: id, Name: id}
	}
	rows, err := db.QueryContext(ctx, `SELECT source,name,url,enabled,grants,added FROM gitlab_sources WHERE workspace=$1 AND project_id=$2 AND origin=$3`, s.owner, p, s.cfg.Origin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b Binding
		var enabled, added bool
		var raw []byte
		if err := rows.Scan(&b.Source, &b.Name, &b.URL, &enabled, &raw, &added); err != nil {
			return nil, err
		}
		if _, defaultSource := view.access[b.Source]; !enabled || (!added && !defaultSource) {
			delete(view.access, b.Source)
			continue
		}
		if err = json.Unmarshal(raw, &b.Grants); err != nil {
			return nil, err
		}
		view.access[b.Source] = b
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	view.sources = make([]string, 0, len(view.access))
	for id, b := range view.access {
		if admin {
			b.Access = "admin"
			for name := range b.Grants {
				if view.members[name] == "" {
					delete(b.Grants, name)
				} else if view.members[name] == "viewer" {
					b.Grants[name] = "read"
				}
			}
		} else {
			b.Access = b.Grants[login]
			if b.Access == "review" && !actor.CanEdit(p) {
				b.Access = "read"
			}
			b.Grants = nil
			if b.Access != "read" && b.Access != "review" {
				delete(view.access, id)
				continue
			}
		}
		view.access[id] = b
		view.sources = append(view.sources, id)
	}
	slices.SortStableFunc(view.sources, func(a, b string) int {
		// Prefer editable paths for issues accessible through more than one binding.
		if (view.access[a].Access == "review") != (view.access[b].Access == "review") {
			if view.access[a].Access == "review" {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return &view, nil
}

// HTTP calls can outlive a project or source permission. Discard their
// results if the actor or any of the paths has changed in the meantime.
func (s *Service) stillAuthorized(ctx context.Context, p string, db accessReader) bool {
	current, err := s.authorizedOn(ctx, p, db)
	if err != nil || s.admin != current.admin || s.connect != current.connect || !maps.Equal(s.members, current.members) || !slices.Equal(s.sources, current.sources) {
		return false
	}
	for id, b := range s.access {
		if current.access[id].Access != b.Access || !maps.Equal(b.Grants, current.access[id].Grants) {
			return false
		}
	}
	return true
}

func (s *Service) ChangeSource(ctx context.Context, ws, p, ref, action, login, access string) string {
	view, err := s.authorized(ctx, ws, p)
	if err != nil || !view.admin {
		return "unavailable"
	}
	dir, ok := s.cfg.Reader.(Directory)
	if !ok {
		return "unavailable"
	}
	ref = strings.TrimSpace(ref)
	b, known := view.access[ref]
	if action != "add" && !known {
		return "invalid"
	}
	switch action {
	case "add", "test":
		// An arbitrary new URL could expose anything the operator token can see.
		if action == "add" && !view.connect {
			return "unavailable"
		}
		src, err := dir.Resolve(ctx, ref)
		if err != nil || !gitlabreader.ValidSource(src.ID) {
			return "unavailable"
		}
		if action == "test" && ref != src.ID {
			return "unavailable"
		}
		b = Binding{Source: src.ID, Name: src.Name, URL: src.URL}
	case "remove":
	case "grant":
		if view.members[login] == "" || (access == "review" && view.members[login] != "editor") || !slices.Contains([]string{"none", "read", "review"}, access) {
			return "invalid"
		}
	default:
		return "invalid"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Member grants do not change the set of sources used by an administrator.
	if action != "grant" && (s.running[p] || s.publishing[p] > 0) {
		return "busy"
	}
	// UPSERTs preserve concurrent grant edits. A disabled source has no grants
	// and cannot be re-enabled by a late access edit or a connection test.
	const insert = `INSERT INTO gitlab_sources(workspace,project_id,origin,source,name,url,enabled,grants,added)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(workspace,project_id,origin,source) DO UPDATE SET `
	args := []any{ws, p, s.cfg.Origin, b.Source, b.Name, b.URL, action != "remove", "{}", action == "add"}
	update := "name=excluded.name,url=excluded.url,enabled=true"
	switch action {
	case "add":
		update += ",added=true"
	case "test":
		update += " WHERE gitlab_sources.enabled"
	case "remove":
		update = "enabled=false,grants='{}'"
	case "grant":
		update = "grants=gitlab_sources.grants || excluded.grants WHERE gitlab_sources.enabled"
		raw, _ := json.Marshal(map[string]string{login: access})
		args[7] = string(raw)
		if access == "none" {
			args[7] = "{}"
			args = append(args, login)
			update = "grants=gitlab_sources.grants - $10::text WHERE gitlab_sources.enabled"
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "unavailable"
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil || !view.stillAuthorized(ctx, p, tx) {
		return "unavailable"
	}
	result, err := tx.ExecContext(ctx, insert+update, args...)
	if err != nil {
		return "unavailable"
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return "conflict"
	}
	if tx.Commit() != nil {
		return "unavailable"
	}
	return "ok"
}

type IssueRef struct{ Key, Title, URL string }
type IssuePage struct {
	Items   []IssueRef
	More    bool
	Warning string
}

func (s *Service) Browse(ctx context.Context, ws, p, source, search string, first int, after string) (IssuePage, error) {
	view, err := s.authorized(ctx, ws, p)
	if err != nil {
		return IssuePage{Warning: "source"}, nil
	}
	dir, ok := s.cfg.Reader.(Directory)
	if !ok {
		return IssuePage{Warning: "source"}, nil
	}
	ids := view.sources
	if source != "" {
		if _, ok := view.access[source]; !ok {
			return IssuePage{Warning: "source"}, nil
		}
		ids = []string{source}
	}
	// Sort by canonical key, independent of GitLab's changing update order.
	// Keep at most one page plus a lookahead, even for large repositories.
	var page IssuePage
	query := strings.ToLower(strings.TrimSpace(search))
	for _, id := range ids {
		err = dir.Browse(ctx, id, func(i gitlabreader.Issue) error {
			key := fmt.Sprintf("%d#%d", i.ProjectID, i.IID)
			if key <= after || !strings.Contains(strings.ToLower(key+" "+i.Title+" "+i.URL), query) {
				return nil
			}
			idx := sort.Search(len(page.Items), func(n int) bool { return page.Items[n].Key >= key })
			if idx < len(page.Items) && page.Items[idx].Key == key {
				return nil
			}
			if idx <= first {
				page.Items = slices.Insert(page.Items, idx, IssueRef{key, i.Title, i.URL})
			}
			if len(page.Items) > first {
				page.More = true
				page.Items = page.Items[:first]
			}
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return IssuePage{}, ctx.Err()
			}
			page.Warning = "source"
		}
	}
	if !view.stillAuthorized(ctx, p, s.db) {
		return IssuePage{Warning: "source"}, nil
	}
	return page, nil
}
