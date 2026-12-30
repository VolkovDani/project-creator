package projectchat

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/storage"
)

type testEmbedding struct{ calls int }

func (e *testEmbedding) Profile() string { return "synthetic-v1" }
func (e *testEmbedding) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls++
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = make([]float32, rag.Dimensions)
		out[i][0] = 1
	}
	return out, nil
}

type afterSearch struct {
	*rag.Service
	after func()
}

func (s afterSearch) Search(ctx context.Context, w, p, q string, n int) ([]rag.Hit, error) {
	hits, err := s.Service.Search(ctx, w, p, q, n)
	if err == nil && s.after != nil {
		s.after()
	}
	return hits, err
}

func searchDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL required")
		}
		t.Skip("PostgreSQL integration requires TEST_DATABASE_URL")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	var random [12]byte
	if _, err = rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := "chat_" + hex.EncodeToString(random[:])
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := storage.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSemanticSearchPostgres(t *testing.T) {
	db := searchDB(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `
		INSERT INTO projects VALUES ('p','w','P','','','now','now'),('other','w','Other','','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at) VALUES
		('a','w','p','Я 📦 заказ',4,'now','now'),('b','w','p','Оплата картой',2,'now','now'),
		('foreign','w','other','Secret',1,'now','now');
		INSERT INTO embedding_profiles(workspace,profile) VALUES ('w','synthetic-v1');`); err != nil {
		t.Fatal(err)
	}
	embed := &testEmbedding{}
	service := rag.New(db, embed)
	for _, id := range []string{"a", "b"} {
		state, err := service.Index(ctx, "w", "p", id)
		if err != nil || state.Status != "ready" {
			t.Fatalf("index %s: %+v %v", id, state, err)
		}
	}
	cfg := projectaccess.Config{Admins: []string{"root"}}
	principal, err := projectaccess.Register(ctx, db, "w", "alice", cfg.Admins)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO project_members VALUES ('w','p','alice','viewer')"); err != nil {
		t.Fatal(err)
	}
	ctx = projectaccess.WithGatewaySession(ctx, "w", principal)
	gate := projectaccess.NewGate(db, cfg)
	scope, err := gate.Authorize(ctx, projectaccess.ActorFromContext(ctx), "p", projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		t.Fatal(err)
	}
	sources := NewSources(gate, service)
	page, err := sources.SemanticSearch(ctx, scope, "заказ", 5)
	if err != nil || page.Partial || len(page.Items) != 2 {
		t.Fatalf("page %+v %v", page, err)
	}
	for _, item := range page.Items {
		if item.Ref.ID == "a" && (item.Ref.Version != 4 || item.Quote != "Я 📦 заказ" || item.Start != 0 || item.End != utf8.RuneCountInString(item.Quote)) {
			t.Fatalf("incorrect source %+v", item)
		}
		if item.Ref.ID == "b" && item.Ref.Version != 2 {
			t.Fatalf("incorrect version %+v", item)
		}
	}
	// An unindexed active requirement makes coverage explicitly partial.
	if _, err = db.ExecContext(ctx, `INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at)
		VALUES ('queued','w','p','Pending source',1,'now','now')`); err != nil {
		t.Fatal(err)
	}
	page, err = sources.SemanticSearch(ctx, scope, "заказ", 5)
	if err != nil || !page.Partial || len(page.Items) != 2 {
		t.Fatalf("incomplete coverage %+v %v", page, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE requirements SET archived_at='now' WHERE id='queued'"); err != nil {
		t.Fatal(err)
	}
	before := embed.calls
	denied := scope
	denied.ProjectID = "other"
	if _, err = sources.SemanticSearch(ctx, denied, "q", 1); !errors.Is(err, projectaccess.ErrUnavailable) || embed.calls != before {
		t.Fatalf("denied embedding: %v calls=%d", err, embed.calls)
	}
	for _, limit := range []int{0, 21} {
		if _, err = sources.SemanticSearch(ctx, scope, "q", limit); !errors.Is(err, rag.ErrInvalid) || embed.calls != before {
			t.Fatalf("invalid limit %d: %v", limit, err)
		}
	}

	// Change the source after retrieval, before current-version verification.
	changed := NewSources(gate, afterSearch{service, func() {
		if _, err := db.ExecContext(ctx, "UPDATE requirements SET text='Новый текст',version=5 WHERE id='a'"); err != nil {
			t.Fatal(err)
		}
	}})
	page, err = changed.SemanticSearch(ctx, scope, "q", 5)
	if err != nil || !page.Partial || len(page.Items) != 1 || page.Items[0].Ref.ID != "b" {
		t.Fatalf("changed source %+v %v", page, err)
	}

	// The profile can change after Search has returned its old hits.
	switched := NewSources(gate, afterSearch{service, func() {
		if _, err := db.ExecContext(ctx, "UPDATE embedding_profiles SET profile='synthetic-v2' WHERE workspace='w'"); err != nil {
			t.Fatal(err)
		}
	}})
	page, err = switched.SemanticSearch(ctx, scope, "q", 5)
	if !errors.Is(err, rag.ErrInactiveProfile) || len(page.Items) != 0 {
		t.Fatalf("profile changed %+v %v", page, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE embedding_profiles SET profile='synthetic-v1' WHERE workspace='w'"); err != nil {
		t.Fatal(err)
	}

	revoked := NewSources(gate, afterSearch{service, func() {
		if _, err := db.ExecContext(ctx, `DELETE FROM project_members WHERE workspace='w' AND project_id='p' AND login='alice';
			INSERT INTO access_audit(workspace,actor,login,project_id,action,previous_value,new_value)
			VALUES('w','root','alice','p','role','viewer','');`); err != nil {
			t.Fatal(err)
		}
	}})
	page, err = revoked.SemanticSearch(ctx, scope, "q", 5)
	if !errors.Is(err, projectaccess.ErrUnavailable) || len(page.Items) != 0 {
		t.Fatalf("revoked %+v %v", page, err)
	}
	before = embed.calls
	if _, err = sources.SemanticSearch(ctx, scope, "q", 5); !errors.Is(err, projectaccess.ErrUnavailable) || embed.calls != before {
		t.Fatalf("revoked session %v", err)
	}
}

func TestSemanticSearchReusesVectorButRefreshesEvidence(t *testing.T) {
	db := searchDB(t)
	ctx := projectaccess.WithLocalSession(t.Context(), "w")
	exec := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO projects VALUES ('p','w','P','','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at)
		VALUES ('r','w','p','Limit 100',1,'now','now');
		INSERT INTO embedding_profiles(workspace,profile) VALUES ('w','synthetic-v1');`)
	gate := projectaccess.NewGate(db, projectaccess.Config{})
	scope, err := gate.Authorize(ctx, projectaccess.ActorFromContext(ctx), "p", projectaccess.Source{Kind: projectaccess.RequirementSource})
	if err != nil {
		t.Fatal(err)
	}
	embed := &testEmbedding{}
	search := func() (Page[Excerpt], error) {
		return NewSources(gate, rag.New(db, embed)).SemanticSearch(ctx, scope, "limit", 1)
	}
	for i, text := range []string{"Limit 100", "Limit 150"} {
		if i == 1 {
			exec("UPDATE requirements SET text='Limit 150', version=2 WHERE id='r'")
		}
		if _, err := rag.New(db, embed).Index(ctx, "w", "p", "r"); err != nil {
			t.Fatal(err)
		}
		before := embed.calls
		page, err := search()
		if err != nil || page.Partial || len(page.Items) != 1 || page.Items[0].Quote != text || page.Items[0].Ref.Version != i+1 {
			t.Fatalf("revision %d: %+v %v", i+1, page, err)
		}
		if i == 1 && embed.calls != before {
			t.Fatal("repeated query embedded again after service restart")
		}
	}
	exec("INSERT INTO project_archives(workspace,project_id) VALUES('w','p')")
	before := embed.calls
	page, err := search()
	if !errors.Is(err, projectaccess.ErrUnavailable) || len(page.Items) != 0 || embed.calls != before {
		t.Fatalf("archived project: %+v %v", page, err)
	}
}
