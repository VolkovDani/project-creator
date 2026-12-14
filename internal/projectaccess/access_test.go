package projectaccess

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/storage"
)

func TestRoles(t *testing.T) {
	p := Principal{Login: "alice", Roles: map[string]string{"a": "viewer", "b": "editor", "c": "admin"}}
	if !p.Allows("a") || p.CanEdit("a") || !p.CanEdit("b") || p.CanManage("b") || !p.CanManage("c") || p.Allows("d") {
		t.Fatal("wrong role permissions")
	}
	other := p
	other.Login = "bob"
	if p.CursorScope("w") == other.CursorScope("w") {
		t.Fatal("shared cursors")
	}
	for _, all := range []Principal{{}, {Login: "alice", SystemAdmin: true}} {
		if !all.CanManage("d") || all.Restricted() {
			t.Fatal("missing unrestricted access")
		}
	}
}

func TestGatewayAccess(t *testing.T) {
	db := accessDB(t)
	ctx := t.Context()
	admins := []string{"root"}
	login := func(name string) Principal {
		t.Helper()
		p, e := Register(ctx, db, "w", name, admins)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	if e := CheckLocal(ctx, db); e != nil {
		t.Fatal(e)
	}
	root := login("root")
	alice := login("Alice")
	if alice.Login != "alice" || alice.CanCreate || alice.SystemAdmin || !root.SystemAdmin || !root.CanCreate || CheckLocal(ctx, db) == nil {
		t.Fatalf("default grants %+v %+v", root, alice)
	}
	login("alice")
	login("bob")
	if _, e := Register(ctx, db, "other", "outside", admins); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec(`INSERT INTO projects VALUES ('p','w','Legacy','','','now','now'),('q','w','Second','','','now','now'),('x','other','Outside','','','now','now')`); e != nil {
		t.Fatal(e)
	}
	as := func(p Principal) context.Context { return WithPrincipal(ctx, p) }
	if _, e := Matrix(as(alice), db, "w", "p", false); !errors.Is(e, ErrForbidden) {
		t.Fatalf("leaked matrix: %v", e)
	}
	m, e := Matrix(as(root), db, "w", "", true)
	if e != nil || len(m.Users) != 3 || len(m.Projects) != 2 {
		t.Fatalf("legacy: %+v %v", m, e)
	}
	if e := SetCreation(as(alice), db, "w", "alice", true, alice.Revision); !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
	if e := SetCreation(as(root), db, "w", "ALICE", true, m.Revision); e != nil {
		t.Fatal(e)
	}
	alice = login("alice")
	if !alice.CanCreate {
		t.Fatal("no grant")
	}
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO projects VALUES ('new','w','New','','','now','now')"); e != nil {
		t.Fatal(e)
	}
	if e = AssignCreator(as(alice), tx, "w", "new"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if !login("alice").CanManage("new") {
		t.Fatal("missing creator grant")
	}
	batch := []Change{{"p", "Alice", "", "admin"}, {"q", "bob", "", "admin"}}
	if e := ChangeRoles(as(root), db, "w", batch, m.Revision); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
	apply := func(want error, who string, changes ...Change) {
		t.Helper()
		actor := login(who)
		if e := ChangeRoles(as(actor), db, "w", changes, actor.Revision); !errors.Is(e, want) {
			t.Fatalf("expected %v, got %v", want, e)
		}
	}
	apply(nil, "root", batch...)
	apply(ErrForbidden, "alice", Change{"p", "bob", "", "viewer"}, Change{"q", "alice", "", "viewer"})
	apply(ErrInvalid, "root", Change{"p", "outside", "", "admin"})
	apply(ErrInvalid, "root", Change{"x", "alice", "", "admin"})
	apply(ErrStale, "root", Change{"p", "bob", "editor", "viewer"})
	apply(ErrLastAdmin, "root", Change{"p", "bob", "", "viewer"}, Change{"q", "bob", "admin", ""})
	if login("bob").Allows("p") {
		t.Fatal("partial commit")
	}
	apply(nil, "alice", Change{"p", "alice", "admin", "editor"}, Change{"p", "bob", "", "admin"})
	alice = login("alice")
	if e := Leave(as(alice), db, "w", "p", alice.Revision); e != nil {
		t.Fatal(e)
	}
	bob := login("bob")
	if e := Leave(as(bob), db, "w", "p", bob.Revision); !errors.Is(e, ErrLastAdmin) {
		t.Fatal(e)
	}
	if login("alice").Allows("p") {
		t.Fatal("leave failed")
	}
	if _, e := Audit(as(bob), db, "w", "", 10, 0); !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
	audit, e := Audit(as(bob), db, "w", "p", 20, 0)
	if e != nil || len(audit) != 4 || audit[0].Action != "leave" || audit[0].PreviousValue != "editor" {
		t.Fatalf("audit: %+v %v", audit, e)
	}
	all, e := Audit(as(root), db, "w", "", 20, 0)
	if e != nil || len(all) != 10 {
		t.Fatalf("global audit %+v %v", all, e)
	}
	var access, directory int
	if e := db.QueryRow("SELECT count(*) FILTER(WHERE 'access'=ANY(keys)), count(*) FILTER(WHERE 'directory'=ANY(keys)) FROM cache_events WHERE workspace='w'").Scan(&access, &directory); e != nil || access != 5 || directory != 3 {
		t.Fatalf("events %d %d %v", access, directory, e)
	}
}
func accessDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	target, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	admin, err := storage.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := fmt.Sprintf("access_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	params := target.Query()
	params.Set("search_path", schema+",public")
	target.RawQuery = params.Encode()
	db, err := storage.Open(target.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestLocalArchiveAuditWithoutGateway(t *testing.T) {
	db := accessDB(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = RecordArchive(ctx, tx, "w", "p", true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var actor string
	if err = db.QueryRow("SELECT actor FROM access_audit WHERE action='archive' AND workspace='w' AND project_id='p'").Scan(&actor); err != nil || actor != "[local]" {
		t.Fatalf("local audit %s %v", actor, err)
	}
	if err = CheckLocal(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentLegacyAssignments(t *testing.T) {
	db := accessDB(t)
	ctx := t.Context()
	admins := []string{"root"}
	for _, login := range []string{"root", "one", "two"} {
		if _, err := Register(ctx, db, "w", login, admins); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO projects VALUES('legacy','w','Legacy','','','now','now')"); err != nil {
		t.Fatal(err)
	}
	root, err := Lookup(ctx, db, "w", "root", admins)
	if err != nil {
		t.Fatal(err)
	}
	ctx = WithPrincipal(ctx, root)
	// Both previews used the same revision, but target different users.
	// Only one may commit, even if the second row has no role conflict.
	ready := make(chan struct{})
	result := make(chan error, 2)
	for _, login := range []string{"one", "two"} {
		go func() {
			<-ready
			result <- ChangeRoles(ctx, db, "w", []Change{{"legacy", login, "", "viewer"}}, root.Revision)
		}()
	}
	close(ready)
	first, second := <-result, <-result
	if !((first == nil && errors.Is(second, ErrStale)) || (second == nil && errors.Is(first, ErrStale))) {
		t.Fatalf("concurrent grants: %v, %v", first, second)
	}
	m, err := Matrix(ctx, db, "w", "", true)
	if err != nil || len(m.Projects) != 1 || len(m.Projects[0].Members) != 1 {
		t.Fatalf("legacy viewer %+v %v", m, err)
	}
	member := m.Projects[0].Members[0]
	if err = ChangeRoles(ctx, db, "w", []Change{{"legacy", member.Login, "viewer", "admin"}}, m.Revision); err != nil {
		t.Fatal(err)
	}
	m, err = Matrix(ctx, db, "w", "", true)
	if err != nil || len(m.Projects) != 0 {
		t.Fatalf("managed project listed without admins %+v %v", m, err)
	}
}
