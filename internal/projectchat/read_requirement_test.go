package projectchat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
)

func TestReadRequirementPostgres(t *testing.T) {
	db := searchDB(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `
		INSERT INTO projects VALUES ('p','w','P','','','now','now'),('q','w','Q','','','now','now'),('z','other','Z','','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at,archived_at) VALUES
		('r','w','p','old',1,'now','now',NULL),('old','w','p','archived',1,'now','now','now'),
		('foreign','w','q','foreign',1,'now','now',NULL),('other','other','z','other',1,'now','now',NULL);
		UPDATE requirements SET text='Я 📦 заказ',version=2 WHERE id='r';`); err != nil {
		t.Fatal(err)
	}
	cfg := projectaccess.Config{Admins: []string{"root"}}
	alice, err := projectaccess.Register(ctx, db, "w", "alice", cfg.Admins)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_members VALUES ('w','p','alice','viewer')"); err != nil {
		t.Fatal(err)
	}
	ctx = projectaccess.WithGatewaySession(ctx, "w", alice)
	gate := projectaccess.NewGate(db, cfg)
	scope, err := gate.Authorize(ctx, projectaccess.ActorFromContext(ctx), "p", projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSources(gate, nil)
	for _, tc := range []struct {
		start, end int
		quote      string
	}{{2, 3, "📦"}, {0, 1, "Я"}, {4, 9, "заказ"}} {
		ev, err := s.ReadRequirement(ctx, scope, "r", tc.start, tc.end)
		if err != nil || ev.Ref.ID != "r" || ev.Ref.Version != 2 || ev.Quote != tc.quote || ev.Start == nil || *ev.Start != tc.start || *ev.End != tc.end || !strings.Contains(ev.Ref.URL, "version=2") {
			t.Fatalf("read %+v %v", ev, err)
		}
	}
	run := NewRunEvidence()
	id, ev, err := s.ReadRequirementForRun(ctx, scope, run, "r", 2, 3)
	if err != nil || !strings.HasPrefix(id, "E") || ev.Quote != "📦" {
		t.Fatalf("registered %s %+v %v", id, ev, err)
	}
	originalID := id
	otherRun := NewRunEvidence()
	otherID, _, err := s.ReadRequirementForRun(ctx, scope, otherRun, "r", 2, 3)
	if err != nil || otherID == originalID {
		t.Fatalf("run IDs must differ: %s %s %v", originalID, otherID, err)
	}
	id, _, err = s.ReadRequirementForRun(ctx, scope, run, "r", 2, 3)
	if err != nil || id != originalID || len(run.Snapshot()) != 1 {
		t.Fatalf("duplicate %s %v", id, err)
	}
	for _, id := range []string{"missing", "old", "foreign", "other", ""} {
		if ev, err := s.ReadRequirement(ctx, scope, id, 0, 1); !errors.Is(err, projectaccess.ErrUnavailable) || ev.Ref.ID != "" {
			t.Fatalf("id %q: %+v %v", id, ev, err)
		}
	}
	for _, span := range [][2]int{{-1, 1}, {0, 0}, {3, 2}, {0, 10}, {1, 2}, {0, 1001}} {
		if _, _, err = s.ReadRequirementForRun(ctx, scope, run, "r", span[0], span[1]); !errors.Is(err, rag.ErrInvalid) || len(run.Snapshot()) != 1 {
			t.Fatalf("span %v: %v", span, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err = s.ReadRequirementForRun(cancelled, scope, run, "r", 0, 1); !errors.Is(err, context.Canceled) || len(run.Snapshot()) != 1 {
		t.Fatalf("cancel: %v", err)
	}
	// A later read always uses the current version, independently of prior search.
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET text='Новый текст',version=3 WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	latest, err := s.ReadRequirement(ctx, scope, "r", 0, 5)
	if err != nil || latest.Ref.Version != 3 || latest.Quote != "Новый" || ev.Ref.Version != 2 || ev.Quote != "📦" {
		t.Fatalf("versions %+v %+v %v", latest, ev, err)
	}
}
