package projectchat

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func TestTextSearchPostgres(t *testing.T) {
	db := searchDB(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `
		INSERT INTO projects VALUES ('p','w','P','','','now','now'),('q','w','Q','','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at,archived_at,identifier) VALUES
		('a','w','p','Order 100% a_b',4,'same','same',NULL,'CODE-1'),
		('b','w','p','Order second',2,'same','same',NULL,'CODE-2'),
		('old','w','p','Order archived',1,'same','same','now','OLD'),
		('foreign','w','q','Order foreign',1,'same','same',NULL,'OTHER');`); err != nil {
		t.Fatal(err)
	}
	cfg := projectaccess.Config{Admins: []string{"root"}}
	alice, err := projectaccess.Register(ctx, db, "w", "alice", cfg.Admins)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := projectaccess.Register(ctx, db, "w", "bob", cfg.Admins)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_members VALUES ('w','p','alice','viewer'),('w','p','bob','viewer')"); err != nil {
		t.Fatal(err)
	}
	as := func(p projectaccess.Principal) (context.Context, Scope) {
		t.Helper()
		c := projectaccess.WithGatewaySession(ctx, "w", p)
		scope, err := projectaccess.NewGate(db, cfg).Authorize(c, projectaccess.ActorFromContext(c), "p", projectaccess.Source{Kind: projectaccess.RequirementSource})
		if err != nil {
			t.Fatal(err)
		}
		return c, scope
	}
	ac, scope := as(alice)
	bc, bscope := as(bob)
	s := NewSources(projectaccess.NewGate(db, cfg), nil)
	s.textPageSize = 1
	first, err := s.TextSearch(ac, scope, " order ", nil)
	if err != nil || len(first.Items) != 1 || first.Items[0].ID != "a" || first.NextCursor == nil || first.Partial {
		t.Fatalf("first %+v %v", first, err)
	}
	wire, err := json.Marshal(first.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"kind": "requirement", "id": "a", "version": float64(4), "url": "/projects/p/requirements?requirement=a&version=4#requirement-a"}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("ref JSON %s", wire)
	}
	second, err := s.TextSearch(ac, scope, "order", first.NextCursor)
	if err != nil || len(second.Items) != 1 || second.Items[0].ID != "b" || second.NextCursor != nil {
		t.Fatalf("second %+v %v", second, err)
	}
	for _, query := range []string{"CODE-1", "%", "_"} {
		page, err := s.TextSearch(ac, scope, query, nil)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != "a" || page.NextCursor != nil {
			t.Fatalf("%q %+v %v", query, page, err)
		}
	}
	for _, tc := range []struct {
		ctx    context.Context
		scope  Scope
		query  string
		cursor *string
	}{
		{ac, scope, "changed", first.NextCursor}, {bc, bscope, "order", first.NextCursor},
		{ac, scope, "order", strptr("bad")},
	} {
		if page, err := s.TextSearch(tc.ctx, tc.scope, tc.query, tc.cursor); err == nil || len(page.Items) != 0 {
			t.Fatalf("accepted cursor %+v %v", page, err)
		}
	}
	// A cursor cannot continue once its anchor is archived.
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET archived_at='now' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TextSearch(ac, scope, "order", first.NextCursor); err == nil {
		t.Fatal("archived anchor accepted")
	}
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET archived_at=NULL WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	// An ordinary archived-list cursor must never be accepted by chat.
	archived := base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"k":"archived-requirements","s":"w\u0000p","x":"same","i":"old"}`))
	if _, err = s.TextSearch(ac, scope, "order", &archived); err == nil {
		t.Fatal("archived cursor accepted")
	}
	wrong := scope
	wrong.ProjectID = "q"
	if _, err = s.TextSearch(ac, wrong, "order", first.NextCursor); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("foreign project: %v", err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
		VALUES('w','root','bob','p','role','viewer','editor')`); err != nil {
		t.Fatal(err)
	}
	ac, newScope := as(alice)
	if _, err = s.TextSearch(ac, newScope, "order", first.NextCursor); err == nil {
		t.Fatal("old rights cursor accepted")
	}
	if _, err = db.ExecContext(ctx, "DELETE FROM project_members WHERE workspace='w' AND project_id='p' AND login='alice'"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TextSearch(ac, newScope, "order", first.NextCursor); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("revoked: %v", err)
	}
}

func strptr(s string) *string { return &s }

func TestTextSearchInputRejectsControlsAndDuplicates(t *testing.T) {
	for _, raw := range []string{
		`{"query":"a","projectId":"p"}`, `{"query":"a","archived":false}`,
		`{"query":"a","query":"b"}`, `{"QUERY":"a"}`,
		`{"query":"a","cursor":null,"cursor":"x"}`, `{"query":"a"} {}`,
	} {
		if _, err := ParseTextSearchInput([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if _, err := ParseTextSearchInput([]byte(`{"query":"a","cursor":null}`)); err != nil {
		t.Fatal(err)
	}
}
