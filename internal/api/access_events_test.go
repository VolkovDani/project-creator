package api

import (
	"bufio"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/processgraph"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

func viewerEventContext(t *testing.T, db *sql.DB, projects ...string) context.Context {
	t.Helper()
	viewer := projectaccess.Principal{Login: "viewer", Roles: map[string]string{}}
	if _, err := db.Exec("INSERT INTO access_users(workspace,login) VALUES ('a','viewer')"); err != nil {
		t.Fatal(err)
	}
	for _, id := range projects {
		viewer.Roles[id] = "viewer"
		if _, err := db.Exec("INSERT INTO projects VALUES ($1,'a','Visible','G','','now','now')", id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO project_members VALUES ('a',$1,'viewer','viewer')", id); err != nil {
			t.Fatal(err)
		}
	}
	return projectaccess.WithPrincipal(t.Context(), viewer)
}

func TestViewerEventStreamResetsAndFiltersProjectData(t *testing.T) {
	db := eventDB(t)
	ctx := viewerEventContext(t, db, "visible")
	if _, err := db.Exec(`
		INSERT INTO cache_events(id,workspace,keys) VALUES
		 ('hidden-cursor','a',ARRAY['projects','project:visible:analysis','project:visible:analysis:requirements']),
		 ('old-visible-event','a',ARRAY['projects','project:visible','project:visible:requirements']);
	`); err != nil {
		t.Fatal(err)
	}

	generator := &gatedProcessGraphGenerator{
		apiSummaryGenerator: apiSummaryGenerator{text: func(analysis.Source) string { return "Summary." }},
	}
	runs := processgraph.NewBackgroundRuns(generator)
	t.Cleanup(runs.Close)
	for _, projectID := range []string{"visible", "visible:analysis"} {
		target := processgraph.Target{Workspace: "a", Project: projectID, Mode: processgraph.RequirementMode}
		request := processgraph.Request{
			Mode: processgraph.RequirementMode, Anchor: processgraph.Anchor{Name: "Run for " + projectID},
			Sources: []processgraph.Source{{ID: "r", Text: "Dispatch the delivery.", Version: 1}},
		}
		run, err := runs.Start(ctx, target, request, "snapshot", false, nil)
		if err != nil || run.Status != "insufficient" || run.Run == nil {
			t.Fatalf("seed graph progress for %q: %+v %v", projectID, run, err)
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		viewer, _ := projectaccess.FromContext(ctx)
		r = r.WithContext(projectaccess.WithPrincipal(r.Context(), viewer))
		serveEventsWithProfiles(db, "a", w, r, 5*time.Millisecond, time.Second, runs)
	}))
	t.Cleanup(server.Close)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Last-Event-ID", "missing-cursor")
	client := &http.Client{Timeout: 4 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	scanner := bufio.NewScanner(response.Body)
	next := func() string {
		t.Helper()
		var lines []string
		for scanner.Scan() {
			if line := scanner.Text(); line != "" {
				lines = append(lines, line)
				continue
			}
			block := strings.Join(lines, "\n")
			if strings.Contains(block, "event: ") {
				return block
			}
			lines = nil
		}
		t.Fatalf("stream closed before next event: %v", scanner.Err())
		return ""
	}
	if got := next(); !strings.Contains(got, "event: cache.reset") {
		t.Fatalf("first event = %q", got)
	}
	if got := next(); !strings.HasPrefix(got, "event: process_graph.progress\n") || !strings.Contains(got, `"topic":"Run for visible"`) {
		t.Fatalf("graph progress = %q", got)
	}

	if _, err := db.Exec(`
		INSERT INTO projects VALUES
		 ('visible:analysis','a','Private project','G','','now','now'),
		 ('other','a','Another','G','','now','now');
 UPDATE projects SET name='Changed' WHERE id='visible';
		INSERT INTO cache_events(id,workspace,keys) VALUES
		 ('hidden-live','a',ARRAY['projects','project:visible:analysis','project:visible:analysis:requirements']),
		 ('workspace-live','a',ARRAY['chat-model-limits']);
	`); err != nil {
		t.Fatal(err)
	}
	if got := next(); !strings.Contains(got, "event: cache.invalidate\n") ||
		!strings.Contains(got, `"keys":["projects","project:visible","project:visible:requirements"]`) {
		t.Fatalf("first live event = %q", got)
	}
	if got := next(); !strings.Contains(got, "event: cache.invalidate\n") || !strings.Contains(got, `"keys":["chat-model-limits"]`) {
		t.Fatalf("workspace event = %q", got)
	}
	if _, err := db.Exec("DELETE FROM project_members WHERE login='viewer'"); err != nil {
		t.Fatal(err)
	}
	if got := next(); !strings.Contains(got, "event: access.changed") || !strings.Contains(got, "visible") {
		t.Fatalf("revocation event: %q", got)
	}
}

func TestViewerEventBatchFiltersBeforeReadingAnalysisSnapshots(t *testing.T) {
	db := eventDB(t)
	ctx := viewerEventContext(t, db, "visible:team")
	if _, err := db.Exec(`
		INSERT INTO projects VALUES
		 ('hidden','a','Private project','G','','now','now'),
		 ('other','a','Another','G','','now','now');
	`); err != nil {
		t.Fatal(err)
	}
	start, err := readEventBatch(ctx, db, "a", eventCursor{})
	if err != nil {
		t.Fatal(err)
	}

	// Reading this hidden snapshot would fail its []string JSON decode.
	if _, err := db.Exec(`
		INSERT INTO analysis_runs(id,workspace,project_id,status,generator_profile,embedding_profile,source_signature,sources,lease_until,missing_requirement_ids)
		VALUES
		 ('hidden-run','a','hidden','running','g','e',md5(''),'[]','infinity','{}'),
		 ('visible-run','a','visible:team','running','g','e',md5(''),'[]','infinity','[]');
	`); err != nil {
		t.Fatal(err)
	}
	batch, err := readEventBatch(ctx, db, "a", start.cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.events) != 1 || len(batch.progress) != 1 || batch.progress[0].ProjectID != "visible:team" ||
		batch.progress[0].RunID != "visible-run" {
		t.Fatalf("visible events = %+v, progress = %+v", batch.events, batch.progress)
	}
}

func TestManagedStreamRechecksSnapshotScope(t *testing.T) {
	db := eventDB(t)
	ctx := viewerEventContext(t, db, "p")
	p, _ := projectaccess.FromContext(ctx)
	_, hash, _ := strings.Cut(p.CursorScope("a"), "\x00")
	if _, err := db.Exec("DELETE FROM project_members WHERE login='viewer'"); err != nil {
		t.Fatal(err)
	}
	refreshed, err := projectaccess.Lookup(ctx, db, "a", "viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(projectaccess.WithPrincipal(ctx, refreshed), 150*time.Millisecond)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "GET", "/events", nil)
	req.Header.Set("Last-Event-ID", hash+":previous")
	w := httptest.NewRecorder()
	serveEventsWithTiming(db, "a", w, req, time.Second, time.Second)
	if !strings.Contains(w.Body.String(), "event: access.changed") {
		t.Fatalf("missed offline change: %s", w.Body)
	}
}
func TestGatewayProjectEventIncludesGitLab(t *testing.T) {
	keys := []string{"projects", "project:a:b", "project:a:b:requirements", "project:a:b:classifications", "project:a:b:classification-profile", "project:a:b:gitlab"}
	if p, ok := journalProject(keys); !ok || p != "a:b" {
		t.Error(p, ok)
	}
	keys[5] = "project:private:gitlab"
	if _, ok := journalProject(keys); ok {
		t.Fatal("mixed scope")
	}
}

func TestNewMembershipPreservesPendingCreate(t *testing.T) {
	db := eventDB(t)
	ctx := viewerEventContext(t, db)
	if _, err := db.Exec(`INSERT INTO projects VALUES ('new','a','New','G','','now','now');
 INSERT INTO project_members VALUES ('a','new','viewer','admin')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "GET", "/events", nil)
	w := httptest.NewRecorder()
	serveEventsWithTiming(db, "a", w, req, time.Second, time.Second)
	if !strings.Contains(w.Body.String(), "id: \nevent: cache.reset") {
		t.Fatalf("new membership reset the session: %s", w.Body)
	}
}
