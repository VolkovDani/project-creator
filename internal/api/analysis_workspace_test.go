package api

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
)

type workspaceAnalysisGenerator struct {
	collisionGenerator
	mu    sync.Mutex
	pairs []analysis.Pair
}

func (g *workspaceAnalysisGenerator) Compare(ctx context.Context, pair analysis.Pair) (analysis.Finding, error) {
	g.mu.Lock()
	g.pairs = append(g.pairs, pair)
	g.mu.Unlock()
	return g.collisionGenerator.Compare(ctx, pair)
}

func TestAnalysisWorkerHonorsConfiguredWorkspacesAfterRestart(t *testing.T) {
	dsn := testDatabase(t)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Hold the coordinator lock across the initial server's lifetime so every
	// run is queued durably before the restart changes the workspace tokens.
	lock, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.Exec(`SELECT pg_advisory_xact_lock(724183093)`); err != nil {
		t.Fatal(err)
	}

	generator := &workspaceAnalysisGenerator{}
	ctx := context.Background()
	runs := map[string]string{}
	func() {
		initial, err := NewWithProviders(dsn, map[string]string{"token-a": "a", "token-b": "b"}, nil, generator)
		if err != nil {
			t.Fatal(err)
		}
		defer initial.Close()
		// Enqueue the permitted project last. Its completion proves that the
		// worker has had a chance to inspect earlier runs and replacements.
		for _, project := range []string{"queued", "mismatched", "replacement", "permitted"} {
			workspace := "b"
			if project == "permitted" {
				workspace = "a"
			}
			if _, err := db.Exec(`INSERT INTO projects VALUES ($1,$2,'Project','Goal','','now','now')`, project, workspace); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{"-one", "-two"} {
				id := project + suffix
				if _, err := db.Exec(`INSERT INTO requirements VALUES ($1,$2,$3,$4,1,'now','now')`, id, workspace, project, "Requirement "+id); err != nil {
					t.Fatal(err)
				}
			}
			opts := analysis.Options{Mode: "all", Threshold: .65}
			run, err := initial.analysis.StartWithOptions(ctx, workspace, project, opts)
			if err != nil {
				t.Fatal(err)
			}
			runs[project] = run.ID
			switch project {
			case "mismatched":
				if _, err := db.Exec(`UPDATE analysis_runs SET generator_profile='previous-profile' WHERE id=$1`, run.ID); err != nil {
					t.Fatal(err)
				}
			case "replacement":
				if _, err := initial.analysis.Replace(ctx, workspace, project, run.ID, opts, "cancel"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}()
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}

	server, err := NewWithProviders(dsn, map[string]string{"token-a": "a"}, nil, generator)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	deadline := time.Now().Add(10 * time.Second)
	for {
		run, err := server.analysis.Get(ctx, "a", "permitted", runs["permitted"])
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != "running" {
			if run.Status != "completed" || run.CompletedPairs != 1 {
				t.Fatalf("permitted run: %+v", run)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("permitted run remained queued")
		}
		time.Sleep(10 * time.Millisecond)
	}

	for _, project := range []string{"queued", "mismatched"} {
		var status, worker, stage string
		if err := db.QueryRow(`SELECT status,worker_id,stage FROM analysis_runs WHERE id=$1`, runs[project]).Scan(&status, &worker, &stage); err != nil {
			t.Fatal(err)
		}
		if status != "running" || worker != "" || stage != "checking_index" {
			t.Errorf("excluded %s run changed: status=%q worker=%q stage=%q", project, status, worker, stage)
		}
	}
	var successor sql.NullString
	if err := db.QueryRow(`SELECT successor_id FROM analysis_replacements WHERE run_id=$1`, runs["replacement"]).Scan(&successor); err != nil {
		t.Fatal(err)
	}
	if successor.Valid {
		t.Errorf("excluded replacement activated successor %q", successor.String)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.pairs) != 1 {
		t.Fatalf("model received %d pairs: %+v", len(generator.pairs), generator.pairs)
	}
	pair := generator.pairs[0]
	if pair.Left.ID != "permitted-one" || pair.Right.ID != "permitted-two" ||
		pair.Left.Text != "Requirement permitted-one" || pair.Right.Text != "Requirement permitted-two" {
		t.Errorf("unexpected model sources: %+v", pair)
	}
}
