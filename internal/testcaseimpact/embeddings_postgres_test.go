package testcaseimpact

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/storage"
)

func impactEmbeddingDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL required")
		}
		t.Skip("set TEST_DATABASE_URL to run the embedding cache PostgreSQL test")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "impact_embeddings_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	setup, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	values := setup.Query()
	values.Set("search_path", schema)
	setup.RawQuery = values.Encode()
	db, err := storage.Open(setup.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at)
		VALUES ('p','ws','Test project','','','now','now'),
		       ('other','ws','Other project','','','now','now')`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestImpactEmbeddingsPersistAndExpireByProject(t *testing.T) {
	db := impactEmbeddingDB(t)
	provider := &fakeImpactEmbedder{profile: "fixture-embedding-v1"}
	retriever := rag.New(db, &testImpactProvider{provider})
	ctx := t.Context()
	cases := []CaseForEmbedding{
		{CaseID: "previous", Fields: []string{"obsolete paraphrase"}},
		{CaseID: "linked", Linked: true},
	}
	check := func(search *EmbeddingSearch, project string) {
		t.Helper()
		ids, partial, err := search.Rank(ctx, Scope{"ws", project}, "obsolete requirement", "current requirement", cases, 0.6, 12)
		if !slices.Equal(ids, []string{"linked", "previous"}) || partial || err != nil {
			t.Fatalf("got candidates %v, partial=%v, error=%v", ids, partial, err)
		}
	}
	check(NewEmbeddingSearch(db, retriever, 0), "p")
	check(NewEmbeddingSearch(db, retriever, 0), "p")
	if len(provider.calls) != 1 {
		t.Fatalf("persisted cache made %d calls, want 1", len(provider.calls))
	}
	if _, err := db.Exec(`UPDATE test_case_impact_embeddings SET created_at='2000-01-01'`); err != nil {
		t.Fatal(err)
	}
	check(NewEmbeddingSearch(db, retriever, 0), "p")
	if len(provider.calls) != 1 {
		t.Fatal("default retention unexpectedly expired a cached embedding")
	}
	check(NewEmbeddingSearch(db, retriever, time.Hour), "p")
	check(NewEmbeddingSearch(db, retriever, time.Hour), "p")
	check(NewEmbeddingSearch(db, retriever, time.Hour), "other")
	if len(provider.calls) != 3 {
		t.Fatalf("expected old rows to refresh once and scope to isolate results, got %d calls", len(provider.calls))
	}
	for _, project := range []string{"p", "other"} {
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM test_case_impact_embeddings WHERE workspace='ws' AND project_id=$1`, project).Scan(&count)
		if err != nil || count != 3 {
			t.Fatalf("cached rows for %s = %d, %v", project, count, err)
		}
	}
}

type testImpactProvider struct {
	fake *fakeImpactEmbedder
}

func (p *testImpactProvider) Profile() string { return p.fake.profile }

func (p *testImpactProvider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return p.fake.EmbedProject(ctx, "", "", p.fake.profile, texts)
}
