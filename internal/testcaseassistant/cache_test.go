package testcaseassistant

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/storage"
)

func TestAssistantCacheScopesAndExpiration(t *testing.T) {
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
	defer admin.Close()
	schema := fmt.Sprintf("assistant_cache_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
	params := target.Query()
	params.Set("search_path", schema+",public")
	target.RawQuery = params.Encode()
	db, err := storage.Open(target.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := NewSQLCache(db, 0)
	scope := Scope{"a", "project"}
	if _, err := db.ExecContext(ctx, `INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at) VALUES('project','a','A','A','','now','now')`); err != nil {
		t.Fatal(err)
	}
	want := Result{Draft: &Draft{Title: "Saved draft"}}
	if err := cache.Save(ctx, scope, "key", want); err != nil {
		t.Fatal(err)
	}
	if got, found, err := NewSQLCache(db, 0).Get(ctx, scope, "key"); err != nil || !found || got.Draft.Title != want.Draft.Title {
		t.Fatalf("reload: %+v, %v, %v", got, found, err)
	}
	if _, found, err := cache.Get(ctx, Scope{"outside", "project"}, "key"); err != nil || found {
		t.Fatalf("cross workspace: %v, %v", found, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE test_case_assistant_cache SET created_at=clock_timestamp()-interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	if _, found, err := NewSQLCache(db, time.Hour).Get(ctx, scope, "key"); err != nil || found {
		t.Fatalf("expired: %v, %v", found, err)
	}
}
