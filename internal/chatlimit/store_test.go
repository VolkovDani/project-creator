package chatlimit

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/storage"
)

func TestInstallationLimitsPersistAndReset(t *testing.T) {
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
	schema := fmt.Sprintf("chat_limit_%d", time.Now().UnixNano())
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
	model := Model{ID: "test-model", Name: "Fixture", Counting: "estimated"}
	store := New(db, []Model{model}, "owner")
	if got, err := store.Lookup(ctx, model.ID); err != nil || got != (Limits{}) {
		t.Fatalf("default: %+v, %v", got, err)
	}
	prompt, response := int32(200), int32(80)
	want := Limits{PromptTokens: int(prompt), ResponseTokens: int(response)}
	if settings, err := store.Set(ctx, "owner", model.ID, &prompt, &response); err != nil || len(settings.RangeErrors) > 0 {
		t.Fatalf("save: %v, %v", settings.RangeErrors, err)
	}
	if settings, err := store.Set(ctx, "owner", model.ID, &prompt, &response); err != nil || len(settings.RangeErrors) > 0 {
		t.Fatalf("save: %v, %v", settings.RangeErrors, err)
	}
	if _, err := store.Set(ctx, "other", model.ID, nil, nil); err == nil {
		t.Fatal("non-owner changed limits")
	}
	reopened := New(db, []Model{model}, "owner")
	if got, err := reopened.Lookup(ctx, model.ID); err != nil || got != want {
		t.Fatalf("saved: %+v, %v", got, err)
	}
	if _, err := reopened.Set(ctx, "owner", model.ID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Lookup(ctx, model.ID); err != nil || got != (Limits{}) {
		t.Fatalf("restored: %+v, %v", got, err)
	}
	var ownerEvents, otherEvents int
	err = db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE workspace='owner'), count(*) FILTER (WHERE workspace<>'owner')
		FROM cache_events WHERE 'chat-model-limits'=ANY(keys)`).Scan(&ownerEvents, &otherEvents)
	if err != nil || ownerEvents != 2 || otherEvents != 0 {
		t.Fatalf("committed settings events: owner=%d other=%d, %v", ownerEvents, otherEvents, err)
	}
}
