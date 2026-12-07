package chatlimit

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/storage"
)

func TestInstallationLimitsPersistAndReset(t *testing.T) {
	db := chatLimitDB(t)
	ctx := t.Context()
	model := Model{ID: "test-model", Name: "Fixture", Counting: "estimated"}
	store := New(db, []Model{model}, "owner")
	if got, err := store.Lookup(ctx, model.ID); err != nil || got != (Limits{}) {
		t.Fatalf("default: %+v, %v", got, err)
	}
	prompt, response := int32(200), int32(80)
	want := Limits{PromptTokens: int(prompt), ResponseTokens: int(response)}
	if settings, err := store.Set(ctx, "owner", model.ID, Input{PromptTokens: &prompt, ResponseTokens: &response}); err != nil || len(settings.FieldErrors) > 0 {
		t.Fatalf("save: %v, %v", settings.FieldErrors, err)
	}
	if settings, err := store.Set(ctx, "owner", model.ID, Input{PromptTokens: &prompt, ResponseTokens: &response}); err != nil || len(settings.FieldErrors) > 0 {
		t.Fatalf("save: %v, %v", settings.FieldErrors, err)
	}
	if _, err := store.Set(ctx, "other", model.ID, Input{}); err == nil {
		t.Fatal("non-owner changed limits")
	}
	reopened := New(db, []Model{model}, "owner")
	if got, err := reopened.Lookup(ctx, model.ID); err != nil || got != want {
		t.Fatalf("saved: %+v, %v", got, err)
	}
	if _, err := reopened.Set(ctx, "owner", model.ID, Input{}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Lookup(ctx, model.ID); err != nil || got != (Limits{}) {
		t.Fatalf("restored: %+v, %v", got, err)
	}
	var ownerEvents, otherEvents int
	err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE workspace='owner'), count(*) FILTER (WHERE workspace<>'owner')
		FROM cache_events WHERE 'chat-model-limits'=ANY(keys)`).Scan(&ownerEvents, &otherEvents)
	if err != nil || ownerEvents != 2 || otherEvents != 0 {
		t.Fatalf("committed settings events: owner=%d other=%d, %v", ownerEvents, otherEvents, err)
	}
}

func chatLimitDB(t *testing.T) *sql.DB {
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
	schema := fmt.Sprintf("chat_limit_%d", time.Now().UnixNano())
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

func TestThinkingBudgetPersistsAcrossLegacyEditsAndRestarts(t *testing.T) {
	db := chatLimitDB(t)
	ctx := t.Context()
	model := Model{ID: "test-model", ReadBudget: func(context.Context) Budget {
		return Budget{SupportsThinkingBudget: true, MaxThinkingTokenBudget: 300, MaxResponseTokens: 200}
	}}
	open := func() *Store { return New(db, []Model{model}, "owner") }
	store := open()
	save := func(input Input) Settings {
		t.Helper()
		got, err := store.Set(ctx, "owner", model.ID, input)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	check := func(want *int32) {
		t.Helper()
		got, err := open().Lookup(ctx, model.ID)
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			if got.ThinkingTokenBudget != nil {
				t.Fatalf("want inherited budget, got %d", *got.ThinkingTokenBudget)
			}
		} else if got.ThinkingTokenBudget == nil || *got.ThinkingTokenBudget != int(*want) {
			t.Fatalf("want persisted budget %d, got %+v", *want, got)
		}
	}
	off, numeric, larger := int32(0), int32(199), int32(200)
	if _, err := db.ExecContext(ctx, "INSERT INTO chat_model_limits(model_id,prompt_tokens,response_tokens) VALUES($1,100,0)", model.ID); err != nil {
		t.Fatal(err)
	}
	check(nil)
	for _, budget := range []*int32{&off, &numeric, &numeric} {
		got := save(Input{ThinkingTokenBudget: budget})
		if len(got.FieldErrors) > 0 {
			t.Fatal(got.FieldErrors)
		}
		check(budget)
	}
	for _, input := range []Input{
		{ResponseTokens: &numeric},
		{ThinkingTokenBudget: &larger},
	} {
		got := save(input)
		if len(got.FieldErrors) != 1 || got.FieldErrors[0].Field != "thinkingTokenBudget" {
			t.Fatalf("missing budget validation: %+v", got)
		}
		check(&numeric)
	}
	if got := save(Input{PromptTokens: &larger}); len(got.FieldErrors) > 0 {
		t.Fatal(got.FieldErrors)
	}
	check(&numeric)
	if got := save(Input{ClearThinkingTokenBudget: true}); len(got.FieldErrors) > 0 {
		t.Fatal(got.FieldErrors)
	}
	check(nil)
	var rows int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM chat_model_limits WHERE model_id=$1", model.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("reset kept settings row: %d %v", rows, err)
	}
	var events int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM cache_events WHERE workspace='owner' AND 'chat-model-limits'=ANY(keys)`).Scan(&events); err != nil || events != 4 {
		t.Fatalf("want four effective setting changes, got %d: %v", events, err)
	}
}

func TestThinkingBudgetCapabilities(t *testing.T) {
	numeric := Budget{SupportsThinkingBudget: true, MaxThinkingTokenBudget: 512, MaxResponseTokens: 1024}
	offOnly := Budget{SupportsThinkingBudget: true}
	for _, tc := range []struct {
		name               string
		budget             Budget
		response, thinking int
		wantMax            int // -1 means valid
		unsupported        bool
	}{
		{"numeric within saved response", numeric, 256, 192, -1, false},
		{"over saved response", numeric, 256, 513, 255, false},
		{"profile ceiling", numeric, 0, 513, 512, false},
		{"negative", numeric, 0, -1, 512, false},
		{"disable without numeric support", offOnly, 0, 0, -1, false},
		{"numeric without numeric support", offOnly, 0, 1, 0, false},
		{"disable unsupported", Budget{}, 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := Settings{Budget: tc.budget, Limits: Limits{ResponseTokens: tc.response, ThinkingTokenBudget: &tc.thinking}}
			settings.validateThinking(true)
			if tc.wantMax == -1 {
				if len(settings.FieldErrors) > 0 {
					t.Fatal(settings.FieldErrors)
				}
				return
			}
			want := FieldError{Field: "thinkingTokenBudget", Unsupported: tc.unsupported, Min: 0, Max: tc.wantMax}
			if len(settings.FieldErrors) != 1 || settings.FieldErrors[0] != want {
				t.Fatalf("want %+v, got %+v", want, settings.FieldErrors)
			}
		})
	}
}
