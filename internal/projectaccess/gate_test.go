package projectaccess

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func gateFixture(t *testing.T) (*sql.DB, *Gate, Actor, Actor, Actor) {
	t.Helper()
	db := accessDB(t)
	ctx := t.Context()
	for _, login := range []string{"alice", "bob", "root"} {
		if _, err := Register(ctx, db, "w", login, []string{"root"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO projects VALUES ('p','w','P','','','now','now'),('q','w','Q','','','now','now'),
		('foreign','other','Foreign','','','now','now'),('archived','w','Archived','','','now','now');
		INSERT INTO project_members VALUES ('w','p','alice','viewer'),('w','q','bob','viewer');
		INSERT INTO project_archives(workspace,project_id) VALUES ('w','archived');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at,archived_at) VALUES
		('r','w','p','synthetic',1,'now','now',NULL),('old','w','p','old',1,'now','now','now'),
		('foreign-r','w','q','foreign',1,'now','now',NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Admins: []string{"root"}}
	actor := func(login string) Actor {
		p, err := Lookup(ctx, db, "w", login, cfg.Admins)
		if err != nil {
			t.Fatal(err)
		}
		return ActorFromContext(WithGatewaySession(ctx, "w", p))
	}
	return db, NewGate(db, cfg), actor("alice"), actor("bob"), actor("root")
}

func TestGateCurrentPermissionsAndSourceBoundaries(t *testing.T) {
	_, gate, alice, bob, root := gateFixture(t)
	ctx := t.Context()
	scope, err := gate.Authorize(ctx, alice, "p", Source{Kind: RequirementSource, ID: "r"})
	if err != nil || scope.Workspace != "w" || scope.ProjectID != "p" || scope.ActorID != "alice" {
		t.Fatalf("viewer scope %+v: %v", scope, err)
	}
	for _, tc := range []struct {
		actor   Actor
		project string
		source  Source
	}{
		{bob, "p", Source{Kind: RequirementSource, ID: "r"}},
		{root, "foreign", Source{Kind: ProjectSource}},
		{root, "archived", Source{Kind: ProjectSource}},
		{alice, "p", Source{Kind: RequirementSource, ID: "old"}},
		{alice, "p", Source{Kind: RequirementSource, ID: "foreign-r"}},
		{root, "p", Source{Kind: "unknown", ID: "r"}},
		{Actor{}, "p", Source{Kind: ProjectSource}},
		{ActorFromContext(WithLocalSession(ctx, "w")), "p", Source{Kind: ProjectSource}},
	} {
		calls := 0
		err := gate.Read(ctx, tc.actor, tc.project, tc.source, func(context.Context, *sql.Tx, Scope) error { calls++; return nil })
		if !errors.Is(err, ErrUnavailable) || calls != 0 || strings.Contains(err.Error(), "foreign") {
			t.Fatalf("unauthorized read: %v calls=%d", err, calls)
		}
	}
	if err := gate.Recheck(ctx, alice, scope, Source{Kind: RequirementSource, ID: "r"}); err != nil {
		t.Fatal(err)
	}
}

func TestGateRevocationAndAsyncRecheck(t *testing.T) {
	db, gate, alice, _, _ := gateFixture(t)
	ctx := t.Context()
	source := Source{Kind: RequirementSource, ID: "r"}
	scope, err := gate.Authorize(ctx, alice, "p", source)
	if err != nil {
		t.Fatal(err)
	}
	// The audit revision changes with the role mutation, as in ChangeRoles.
	if _, err := db.ExecContext(ctx, `DELETE FROM project_members WHERE workspace='w' AND project_id='p' AND login='alice';
		INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
		VALUES('w','root','alice','p','role','viewer','');`); err != nil {
		t.Fatal(err)
	}
	reads, model := 0, 0
	if err := gate.Read(ctx, alice, "p", source, func(context.Context, *sql.Tx, Scope) error { reads++; return nil }); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if err := gate.Use(ctx, alice, scope, []Source{source}, func() error { model++; return nil }); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if reads != 0 || model != 0 {
		t.Fatalf("revoked content used: %d %d", reads, model)
	}
}

func TestGateLocalAndRefreshFailure(t *testing.T) {
	db := accessDB(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `INSERT INTO projects VALUES ('p','w','P','','','now','now')`); err != nil {
		t.Fatal(err)
	}
	gate := NewGate(db, Config{})
	local := ActorFromContext(WithLocalSession(ctx, "w"))
	scope, err := gate.Authorize(ctx, local, "p", Source{Kind: ProjectSource})
	if err != nil || scope.ActorID != "[local]" {
		t.Fatalf("local %+v %v", scope, err)
	}
	if _, err := Register(ctx, db, "w", "alice", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Authorize(ctx, local, "p", Source{Kind: ProjectSource}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unsafe local: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := gate.Authorize(cancelled, local, "p", Source{Kind: ProjectSource}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestGateRechecksEveryDependencyAndRevision(t *testing.T) {
	db, gate, alice, _, _ := gateFixture(t)
	ctx := t.Context()
	source := Source{Kind: RequirementSource, ID: "r"}
	scope, err := gate.Authorize(ctx, alice, "p", source)
	if err != nil {
		t.Fatal(err)
	}

	// A different grant changes the rights revision even when r remains visible.
	if _, err = db.ExecContext(ctx, `INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
		VALUES('w','root','bob','q','role','viewer','editor')`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err = gate.Use(ctx, alice, scope, []Source{source}, func() error { calls++; return nil }); !errors.Is(err, ErrScopeChanged) || calls != 0 {
		t.Fatalf("stale prompt used: %v calls=%d", err, calls)
	}
	scope, err = gate.Authorize(ctx, alice, "p", source)
	if err != nil {
		t.Fatal(err)
	}
	// The second dependency is hidden, even if it would not be cited.
	if err = gate.Recheck(ctx, alice, scope, source, Source{Kind: RequirementSource, ID: "old"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("hidden dependency accepted: %v", err)
	}

	// A single connection proves Use releases the read transaction before work.
	db.SetMaxOpenConns(1)
	err = gate.Use(ctx, alice, scope, []Source{source}, func() error {
		calls++
		_, err := db.ExecContext(ctx, "UPDATE requirements SET archived_at='now' WHERE id='r'")
		return err
	})
	if !errors.Is(err, ErrUnavailable) || calls != 1 {
		t.Fatalf("in-flight archive was not detected: %v calls=%d", err, calls)
	}
}

func TestGateSourcePolicyAndRefreshFailure(t *testing.T) {
	db, _, alice, bob, _ := gateFixture(t)
	ctx := t.Context()
	const restricted SourceKind = "restricted"
	policyFailure := errors.New("sensitive source identifier")
	gate := NewGate(db, Config{Admins: []string{"root"}}, map[SourceKind]SourcePolicy{
		restricted: func(_ context.Context, _ *sql.Tx, scope Scope, id string) (bool, error) {
			if id == "failure" {
				return false, policyFailure
			}
			return scope.ActorID == "alice" && id == "allowed", nil
		},
	})
	if _, err := gate.Authorize(ctx, alice, "p", Source{Kind: restricted, ID: "allowed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Authorize(ctx, alice, "p", Source{Kind: restricted, ID: "hidden"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := gate.Authorize(ctx, bob, "p", Source{Kind: restricted, ID: "allowed"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := gate.Authorize(ctx, alice, "p", Source{Kind: restricted, ID: "failure"}); !errors.Is(err, policyFailure) || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("unsafe policy error: %v", err)
	}
	// A failed refresh must not reuse the cached principal.
	if _, err := db.ExecContext(ctx, "ALTER TABLE access_users RENAME TO unavailable_users; CREATE TABLE access_users (workspace TEXT)"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err := gate.Read(ctx, alice, "p", Source{Kind: RequirementSource, ID: "r"}, func(context.Context, *sql.Tx, Scope) error { calls++; return nil })
	if err == nil || errors.Is(err, ErrUnavailable) || calls != 0 || strings.Contains(err.Error(), "access_users") {
		t.Fatalf("refresh failure: %v calls=%d", err, calls)
	}
}

func TestGateRetainedResourcesRequireIDs(t *testing.T) {
	_, gate, alice, _, _ := gateFixture(t)
	ctx := t.Context()
	scope, err := gate.Authorize(ctx, alice, "p", Source{Kind: RequirementSource})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	err = gate.Use(ctx, alice, scope, []Source{{Kind: RequirementSource}}, func() error { calls++; return nil })
	if !errors.Is(err, ErrUnavailable) || calls != 0 {
		t.Fatalf("collection permission used for retained evidence: %v calls=%d", err, calls)
	}
}

func TestGateRevokedPipelineDoesNoWork(t *testing.T) {
	db, gate, alice, _, root := gateFixture(t)
	ctx := t.Context()
	source := Source{Kind: RequirementSource, ID: "r"}
	scope, err := gate.Authorize(ctx, alice, "p", source)
	if err != nil {
		t.Fatal(err)
	}
	rootPrincipal, err := Lookup(ctx, db, "w", "root", []string{"root"})
	if err != nil {
		t.Fatal(err)
	}
	_ = root
	err = ChangeRoles(WithPrincipal(ctx, rootPrincipal), db, "w", []Change{{ProjectID: "p", Login: "alice", PreviousRole: "viewer"}}, rootPrincipal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	var reads, searches, embeddings, generations int
	if err := gate.Read(ctx, alice, "p", Source{Kind: RequirementSource}, func(context.Context, *sql.Tx, Scope) error {
		reads++
		searches++
		return nil
	}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	for _, work := range []func() error{
		func() error { embeddings++; return nil },
		func() error { generations++; return nil },
	} {
		if err := gate.Use(ctx, alice, scope, []Source{source}, work); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	if reads+searches+embeddings+generations != 0 {
		t.Fatalf("revoked pipeline ran: %d %d %d %d", reads, searches, embeddings, generations)
	}
}

func TestGateWrappedDenialsDoNotDiscloseDetails(t *testing.T) {
	db, _, alice, _, _ := gateFixture(t)
	for _, sentinel := range []error{ErrUnavailable, ErrScopeChanged} {
		t.Run(sentinel.Error(), func(t *testing.T) {
			gate := NewGate(db, Config{Admins: []string{"root"}}, map[SourceKind]SourcePolicy{
				"private": func(context.Context, *sql.Tx, Scope, string) (bool, error) {
					return false, fmt.Errorf("private-source-id: %w", sentinel)
				},
			})
			calls := 0
			err := gate.Read(t.Context(), alice, "p", Source{Kind: "private", ID: "private-source-id"},
				func(context.Context, *sql.Tx, Scope) error { calls++; return nil })
			if err != sentinel || strings.Contains(err.Error(), "private") || calls != 0 {
				t.Fatalf("unsafe denial: %v calls=%d", err, calls)
			}
		})
	}
}

func TestGateViewersHaveDistinctOwners(t *testing.T) {
	db, gate, alice, _, _ := gateFixture(t)
	ctx := t.Context()
	p, err := Register(ctx, db, "w", "carol", []string{"root"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_members VALUES ('w','p','carol','viewer')"); err != nil {
		t.Fatal(err)
	}
	carol := ActorFromContext(WithGatewaySession(ctx, "w", p))
	source := Source{Kind: RequirementSource, ID: "r"}
	a, err := gate.Authorize(ctx, alice, "p", source)
	if err != nil {
		t.Fatal(err)
	}
	c, err := gate.Authorize(ctx, carol, "p", source)
	if err != nil || c.ActorID == a.ActorID {
		t.Fatalf("shared viewer scope: %+v %+v %v", a, c, err)
	}
	if err = gate.Recheck(ctx, carol, a, source); !errors.Is(err, ErrScopeChanged) {
		t.Fatalf("cross-owner reuse: %v", err)
	}
}
