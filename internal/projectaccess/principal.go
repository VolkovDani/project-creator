// Package projectaccess applies workspace-scoped gateway permissions.
package projectaccess

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

var (
	ErrForbidden = errors.New("access denied")
	ErrInvalid   = errors.New("invalid access change")
	ErrLastAdmin = errors.New("last project administrator")
	ErrStale     = errors.New("stale access preview")
)

// A zero value represents a local installation. Gateway authentication must
// establish a non-empty, normalized login before attaching a principal.
type Principal struct {
	Login                  string
	SystemAdmin, CanCreate bool
	Roles                  map[string]string
	Revision               int64
	Admins                 []string
}

func (p Principal) Restricted() bool { return p.Login != "" && !p.SystemAdmin }
func (p Principal) Allows(id string) bool {
	return !p.Restricted() || p.Roles[id] == "viewer" || p.CanEdit(id)
}
func (p Principal) CanEdit(id string) bool   { return p.Roles[id] == "editor" || p.CanManage(id) }
func (p Principal) CanManage(id string) bool { return !p.Restricted() || p.Roles[id] == "admin" }
func (p Principal) CursorScope(workspace string) string {
	if p.Login == "" {
		return workspace
	}
	p.Revision = 0
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%s\x00%x", workspace, sha256.Sum256(data))
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

func CheckLocal(ctx context.Context, db *sql.DB) error {
	var found bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM access_users)").Scan(&found); err != nil {
		return err
	}
	if found {
		return errors.New("database has gateway users; local access disabled")
	}
	return nil
}

// Revision is taken from the durable audit journal, never from the bounded
// cache outbox. New logins alone do not invalidate existing role previews.
const latestRevision = `SELECT COALESCE(max(id),0) FROM access_audit WHERE workspace=$1 AND action<>'register'`

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func Lookup(ctx context.Context, db *sql.DB, workspace, login string, admins []string) (Principal, error) {
	return lookup(ctx, db, workspace, login, admins)
}

func lookup(ctx context.Context, db reader, workspace, login string, admins []string) (Principal, error) {
	login, err := NormalizeLogin(login)
	if err != nil {
		return Principal{}, ErrForbidden
	}
	rows, err := db.QueryContext(ctx, `SELECT u.can_create, (`+latestRevision+`), COALESCE(m.project_id,''), COALESCE(m.role,'')
 FROM access_users u LEFT JOIN project_members m USING(workspace,login)
 WHERE u.workspace=$1 AND u.login=$2`, workspace, login)
	if err != nil {
		return Principal{}, err
	}
	defer rows.Close()
	p := Principal{Login: login, SystemAdmin: slices.Contains(admins, login), Roles: map[string]string{}, Admins: admins}
	found := false
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&p.CanCreate, &p.Revision, &id, &role); err != nil {
			return Principal{}, err
		}
		if id != "" {
			p.Roles[id] = role
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		return Principal{}, err
	}
	if !found {
		return Principal{}, sql.ErrNoRows
	}
	p.CanCreate = p.CanCreate || p.SystemAdmin
	return p, nil
}

func Register(ctx context.Context, db *sql.DB, workspace, login string, admins []string) (Principal, error) {
	p, err := Lookup(ctx, db, workspace, login, admins)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	login, err = NormalizeLogin(login)
	if err != nil {
		return Principal{}, ErrForbidden
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Principal{}, err
	}
	defer tx.Rollback()
	if err = lockChanges(ctx, tx); err != nil {
		return Principal{}, err
	}
	_, err = tx.ExecContext(ctx, `WITH registered AS (
 INSERT INTO access_users(workspace,login) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING workspace,login
 ) INSERT INTO access_audit(workspace,actor,login,action,previous_value,new_value)
 SELECT workspace,login,login,'register','','' FROM registered`, workspace, login)
	if err != nil {
		return Principal{}, err
	}
	if err = tx.Commit(); err != nil {
		return Principal{}, err
	}
	return Lookup(ctx, db, workspace, login, admins)
}

// Refresh reads the grants in the same snapshot used to select journal rows.
func (p Principal) Refresh(ctx context.Context, tx *sql.Tx, ws string) (Principal, error) {
	return lookup(ctx, tx, ws, p.Login, p.Admins)
}
