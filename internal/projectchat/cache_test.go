package projectchat

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func cacheInputs(e Evidence) ActionInputs {
	return ActionInputs{Provider: "local", Profile: "model", ModelRevision: "rev1", Protocol: "p1", PromptVersion: "p1", SchemaVersion: "s1",
		Tools: DefaultToolSpecs(), Settings: GenerationSettings{MaxTokens: 100}, Messages: []Message{{Role: "user", Content: "question"}},
		Evidence: map[string]Evidence{"E1": e}, Dependencies: []Evidence{e}}
}

func TestActionFingerprintInputs(t *testing.T) {
	scope := Scope{Workspace: "w", ProjectID: "p", ActorID: "alice", RightsRevision: 1}
	base := cacheInputs(testEvidence())
	want, err := ActionFingerprint(scope, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Scope, *ActionInputs){
		func(s *Scope, _ *ActionInputs) { s.ActorID = "bob" }, func(s *Scope, _ *ActionInputs) { s.Workspace = "other" },
		func(s *Scope, _ *ActionInputs) { s.ProjectID = "q" }, func(s *Scope, _ *ActionInputs) { s.RightsRevision++ },
		func(_ *Scope, i *ActionInputs) { i.Permissions = []string{"read:requirement"} },
		func(_ *Scope, i *ActionInputs) { i.Provider = "other" },
		func(_ *Scope, i *ActionInputs) { i.Profile = "other" }, func(_ *Scope, i *ActionInputs) { i.ModelRevision = "rev2" },
		func(_ *Scope, i *ActionInputs) { i.Protocol = "p2" }, func(_ *Scope, i *ActionInputs) { i.PromptVersion = "p2" },
		func(_ *Scope, i *ActionInputs) { i.SchemaVersion = "s2" }, func(_ *Scope, i *ActionInputs) { i.Settings.MaxTokens++ },
		func(_ *Scope, i *ActionInputs) { i.Tools = i.Tools[:1] },
		func(_ *Scope, i *ActionInputs) {
			i.Messages = append(i.Messages, Message{Role: "assistant", Content: "a"})
		},
		func(_ *Scope, i *ActionInputs) { i.Evidence = map[string]Evidence{"E2": testEvidence()} },
		func(_ *Scope, i *ActionInputs) {
			e := testEvidence()
			e.Ref.Version = 3
			i.Dependencies = []Evidence{e}
		},
	} {
		s, i := scope, cacheInputs(testEvidence())
		change(&s, &i)
		got, err := ActionFingerprint(s, i)
		if err == nil && got == want {
			t.Fatalf("fingerprint ignored change %+v %+v", s, i)
		}
	}
	a := cacheInputs(testEvidence())
	a.Messages = append(a.Messages, Message{Role: "assistant", Content: "a"})
	b := a
	b.Messages = []Message{a.Messages[1], a.Messages[0]}
	x, _ := ActionFingerprint(scope, a)
	y, _ := ActionFingerprint(scope, b)
	if x == y {
		t.Fatal("message order ignored")
	}
}

func TestActionCachePostgres(t *testing.T) {
	db := searchDB(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `
		INSERT INTO projects VALUES ('p','w','P','','','now','now'),('q','w','Q','','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at)
		VALUES ('r','w','p','Approval required',2,'now','now');`); err != nil {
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
	ev, err := s.ReadRequirement(ctx, scope, "r", 0, 17)
	if err != nil {
		t.Fatal(err)
	}
	inputs := cacheInputs(ev)
	fp, err := ActionFingerprint(scope, inputs)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cache := NewActionCache(db, gate, time.Hour, inputs)
	cache.now = func() time.Time { return now }
	action, err := DecodeAction([]byte(`{"kind":"answer","facts":[{"text":"Approval is required","evidenceIDs":["E1"]}],"conclusions":[]}`), inputs.Tools)
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.PutValidated(ctx, scope, fp, action); err != nil {
		t.Fatal(err)
	}
	// A new cache instance reads the persisted row.
	reopened := NewActionCache(db, gate, time.Hour, inputs)
	reopened.now = cache.now
	if got, hit, err := reopened.Lookup(ctx, scope, fp); err != nil || !hit || got.Kind != "answer" {
		t.Fatalf("reopen %+v %v %v", got, hit, err)
	}
	indefinite := NewActionCache(db, gate, 0, inputs)
	indefinite.now = func() time.Time { return now.AddDate(100, 0, 0) }
	if _, hit, err := indefinite.Lookup(ctx, scope, fp); err != nil || !hit {
		t.Fatalf("indefinite retention %v %v", hit, err)
	}
	now = now.Add(time.Hour)
	if _, hit, err := cache.Lookup(ctx, scope, fp); err != nil || hit {
		t.Fatalf("expiry %v %v", hit, err)
	}
	now = now.Add(-time.Hour)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := cache.PutValidated(ctx, scope, fp, action); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if _, err = db.ExecContext(ctx, "UPDATE project_chat_action_cache SET action='{}' WHERE fingerprint=$1", fp); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := cache.Lookup(ctx, scope, fp); err != nil || hit {
		t.Fatalf("corrupt hit %v %v", hit, err)
	}
	bad := Action{Kind: "answer", Facts: []Fact{{Text: "Claim", EvidenceIDs: []string{"E9"}}}}
	if err = cache.PutValidated(ctx, scope, fp, bad); !errors.Is(err, ErrInvalidCitation) {
		t.Fatalf("bad put %v", err)
	}
	if _, hit, err := cache.Lookup(ctx, scope, fp); err != nil || hit {
		t.Fatalf("invalid put changed cache %v %v", hit, err)
	}
	if err = cache.PutValidated(ctx, scope, fp, action); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET text='Changed',version=3 WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := cache.Lookup(ctx, scope, fp); err != nil || hit {
		t.Fatalf("stale hit %v %v", hit, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET archived_at='now' WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = cache.Lookup(ctx, scope, fp); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("archived source %v", err)
	}
	if _, err = db.ExecContext(ctx, "DELETE FROM project_members WHERE workspace='w' AND project_id='p' AND login='alice'"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = cache.Lookup(ctx, scope, fp); !errors.Is(err, projectaccess.ErrUnavailable) {
		t.Fatalf("revoked %v", err)
	}
}
