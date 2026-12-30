package api

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/storage"
)

func TestIdentifyInstallsOnlyVerifiedProjectSessions(t *testing.T) {
	db, err := storage.Open(testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if _, err = db.ExecContext(ctx, "INSERT INTO projects VALUES ('p','w','P','','','now','now')"); err != nil {
		t.Fatal(err)
	}
	local, err := identify(httptest.NewRequest("GET", "/", nil), db, "w", projectaccess.Config{})
	if err != nil {
		t.Fatal(err)
	}
	localGate := projectaccess.NewGate(db, projectaccess.Config{})
	source := projectaccess.Source{Kind: projectaccess.ProjectSource}
	scope, err := localGate.Authorize(ctx, projectaccess.ActorFromContext(local.Context()), "p", source)
	if err != nil || scope.ActorID != "[local]" {
		t.Fatalf("local session: %+v %v", scope, err)
	}
	if _, err = localGate.Authorize(ctx, projectaccess.ActorFromContext(ctx), "p", source); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("missing session accepted: %v", err)
	}

	cfg, err := projectaccess.ParseConfig("gateway", "root", "X-Login", "X-Gateway-Secret", "synthetic-secret")
	if err != nil {
		t.Fatal(err)
	}
	for _, headers := range []map[string]string{
		{}, {"X-Login": "alice"}, {"X-Login": "alice", "X-Gateway-Secret": "wrong"},
		{"X-Gateway-Secret": "synthetic-secret"},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		if _, err = identify(req, db, "w", cfg); err == nil {
			t.Fatal("missing or invalid gateway credentials accepted")
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Login", "Alice")
	req.Header.Set("X-Gateway-Secret", "synthetic-secret")
	gateway, err := identify(req, db, "w", cfg)
	if err != nil {
		t.Fatal(err)
	}
	gate := projectaccess.NewGate(db, cfg)
	actor := projectaccess.ActorFromContext(gateway.Context())
	if _, err = gate.Authorize(ctx, actor, "p", source); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("ungranted gateway user accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_members VALUES ('w','p','alice','viewer')"); err != nil {
		t.Fatal(err)
	}
	scope, err = gate.Authorize(ctx, actor, "p", source)
	if err != nil || scope.ActorID != "alice" {
		t.Fatalf("gateway session: %+v %v", scope, err)
	}
	if _, err = gate.Authorize(ctx, projectaccess.ActorFromContext(local.Context()), "p", source); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("local session in gateway mode accepted: %v", err)
	}
	if _, err = localGate.Authorize(ctx, projectaccess.ActorFromContext(local.Context()), "p", source); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("local session after gateway installation accepted: %v", err)
	}
}
