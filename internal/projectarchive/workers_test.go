package projectarchive_test

import (
	"context"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/graph"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/classification"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	"github.com/VolkovDani/project-creator/internal/processgraph"
	"github.com/VolkovDani/project-creator/internal/projectarchive"
	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/summary"
)

type blockedProvider struct {
	started, stopped chan string
}

func (p blockedProvider) wait(ctx context.Context, name string) error {
	p.started <- name
	<-ctx.Done()
	p.stopped <- name
	return ctx.Err()
}
func (blockedProvider) Profile() string         { return "archive" }
func (blockedProvider) Digest() string          { return "digest" }
func (blockedProvider) Model() string           { return "model" }
func (blockedProvider) QuestionVersion() string { return "test" }
func (blockedProvider) Provenance() string      { return "fake" }
func (p blockedProvider) Classify(ctx context.Context, _ string) (classification.Prediction, error) {
	return classification.Prediction{}, p.wait(ctx, "classification")
}
func (p blockedProvider) Summarize(ctx context.Context, _ analysis.Source) (string, error) {
	return "", p.wait(ctx, "summary")
}
func (p blockedProvider) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	return nil, p.wait(ctx, "index")
}
func (p blockedProvider) List(ctx context.Context, _ string, _ func(gitlabreader.Issue) error) error {
	return p.wait(ctx, "gitlab")
}
func (p blockedProvider) Get(context.Context, string, int64, int64) (gitlabreader.Issue, error) {
	panic("unexpected issue")
}
func TestArchiveRevokesProviderCallsAndBackfills(t *testing.T) {
	db := archiveDB(t)
	if _, err := db.Exec("DELETE FROM requirements WHERE project_id='p2'"); err != nil {
		t.Fatal(err)
	}
	fake := blockedProvider{make(chan string, 16), make(chan string, 16)}
	w := []string{"w"}
	c := classification.New(db, fake)
	s := summary.New(db, fake)
	r := rag.New(db, fake)
	g := gitlabreview.New(db, "w", &gitlabreview.Config{Reader: fake, Projects: map[string][]string{"p": {"1"}}}, 0)
	defer g.Close()
	if err := c.Start(w); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := s.Start(w); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := r.StartQueue(w); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if g.Run(t.Context(), "w", "p", "") != "started" {
		t.Fatal("gitlab did not start")
	}
	wait := func(ch chan string) {
		t.Helper()
		missing := map[string]bool{"index": true, "summary": true, "classification": true, "gitlab": true}
		for len(missing) > 0 {
			select {
			case worker := <-ch:
				delete(missing, worker)
			case <-time.After(3 * time.Second):
				t.Fatalf("missing calls %v", missing)
			}
		}
	}
	wait(fake.started)
	if _, err := projectarchive.Set(t.Context(), db, "w", "p", true); err != nil {
		t.Fatal(err)
	}
	wait(fake.stopped)
	if g.Run(t.Context(), "w", "p", "") == "started" {
		t.Fatal("archived scan started")
	}
	if err := r.StartQueue(w); err != nil {
		t.Fatal(err)
	}
	if _, err := projectarchive.Set(t.Context(), db, "w", "p", false); err != nil {
		t.Fatal(err)
	}
	if n, err := c.Backfill(t.Context(), "w", "p"); err != nil || n != 0 {
		t.Fatalf("archived work resumed %d %v", n, err)
	}
	select {
	case name := <-fake.started:
		t.Fatalf("unexpected restart %s", name)
	case <-time.After(350 * time.Millisecond):
	}
}

func (p blockedProvider) GenerateProcessGraph(ctx context.Context, _ processgraph.Request) (processgraph.Suggestion, error) {
	return processgraph.Suggestion{}, p.wait(ctx, "graph")
}

func TestArchiveStopsGraphAndRejectsLateAdmission(t *testing.T) {
	db := archiveDB(t)
	fake := blockedProvider{make(chan string, 1), make(chan string, 1)}
	bg := processgraph.NewBackgroundRuns(fake)
	defer bg.Close()
	r := graph.Resolver{DB: db, BackgroundGraphs: bg}
	ctx := graph.WithBudget(graph.WithWorkspace(t.Context(), "w"))
	keyword := "Source"
	args := graph.StartBackgroundProcessGraphArgs{Input: graph.BuildProcessGraphInput{ProjectId: "p", Keyword: &keyword}}
	if run, err := r.StartBackgroundProcessGraph(ctx, args); err != nil || run.Status != "ready" {
		t.Fatalf("start %+v %v", run, err)
	}
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("no graph call")
	}
	if state, err := r.ArchiveProject(ctx, graph.ArchiveProjectArgs{ProjectId: "p"}); err != nil || !state.Archived || state.Active != 1 {
		t.Fatalf("archive %+v %v", state, err)
	}
	select {
	case <-fake.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("graph call still running")
	}
	if run, err := r.StartBackgroundProcessGraph(ctx, args); err == nil && run.Status == "ready" {
		t.Fatal("late admission on archived project")
	}
}

func TestArchiveBlocksSearchEmbedding(t *testing.T) {
	db := archiveDB(t)
	fake := blockedProvider{make(chan string, 1), make(chan string, 1)}
	r := graph.Resolver{DB: db, RAG: rag.New(db, fake)}
	defer r.RAG.Close()
	ctx, cancel := context.WithTimeout(graph.WithBudget(graph.WithWorkspace(t.Context(), "w")), 2*time.Second)
	defer cancel()
	args := graph.SearchRequirementsArgs{ProjectId: "p", Text: "query", Limit: 1}
	done := make(chan struct{})
	go func() { defer close(done); _, _ = r.SearchRequirements(ctx, args) }()
	select {
	case <-fake.started:
	case <-ctx.Done():
		t.Fatal("missing call")
	}
	for _, archive := range []bool{true, false, true} {
		if _, err := projectarchive.Set(ctx, db, "w", "p", archive); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("search continued after archive")
	}
	if _, err := r.SearchRequirements(ctx, args); err == nil {
		t.Fatal("archived search accepted")
	}
	if len(fake.started) != 0 {
		t.Fatal("archived search called provider")
	}
}

func (p blockedProvider) Compare(ctx context.Context, _ analysis.Pair) (analysis.Finding, error) {
	return analysis.Finding{}, p.wait(ctx, "analysis")
}

func TestArchiveCancelsAnalysisOwnedByAnotherWorker(t *testing.T) {
	db := archiveDB(t)
	if _, err := db.Exec("INSERT INTO requirements VALUES('next','w','p','Different source',1,'now','now')"); err != nil {
		t.Fatal(err)
	}
	fake := blockedProvider{make(chan string, 1), make(chan string, 1)}
	worker := analysis.New(db, []string{"w"}, rag.New(db, nil), fake, "")
	defer worker.Close()
	ctx := t.Context()
	run, err := worker.Start(ctx, "w", "p")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-fake.started:
	case <-time.After(3 * time.Second):
		t.Fatal("no analysis call")
	}
	if _, err := projectarchive.Set(ctx, db, "w", "p", true); err != nil {
		t.Fatal(err)
	}
	if _, err := projectarchive.Set(ctx, db, "w", "p", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-fake.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("analysis call still running")
	}
	done, err := worker.Get(ctx, "w", "p", run.ID)
	if err != nil || done.ErrorCode != "CANCELLED" || done.Status != "failed" {
		t.Fatalf("analysis %+v %v", done, err)
	}
}

func TestArchiveCancelsGraphOnOtherServer(t *testing.T) {
	db := archiveDB(t)
	fake := blockedProvider{make(chan string, 1), make(chan string, 1)}
	bg := processgraph.NewBackgroundRuns(fake)
	defer bg.Close()
	r := graph.Resolver{DB: db, BackgroundGraphs: bg}
	ctx := graph.WithBudget(graph.WithWorkspace(t.Context(), "w"))
	keyword := "Source"
	args := graph.StartBackgroundProcessGraphArgs{Input: graph.BuildProcessGraphInput{ProjectId: "p", Keyword: &keyword}}
	if run, err := r.StartBackgroundProcessGraph(ctx, args); err != nil || run.Status != "ready" {
		t.Fatalf("start %+v %v", run, err)
	}
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("no graph call")
	}
	for _, archive := range []bool{true, false} {
		if _, err := projectarchive.Set(ctx, db, "w", "p", archive); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-fake.stopped:
	case <-time.After(time.Second):
		t.Fatal("graph call still running after restore")
	}
}

func TestArchiveInvalidatesGraphBatchesOnOtherServer(t *testing.T) {
	db := archiveDB(t)
	fake := blockedProvider{make(chan string, 1), make(chan string, 1)}
	r := graph.Resolver{DB: db, ProcessGraphRuns: processgraph.NewRunStore(fake)}
	ctx, cancel := context.WithTimeout(graph.WithBudget(graph.WithWorkspace(t.Context(), "w")), 2*time.Second)
	defer cancel()
	keyword := "Source"
	started, err := r.StartProcessGraph(ctx, graph.StartProcessGraphArgs{Input: graph.BuildProcessGraphInput{ProjectId: "p", Keyword: &keyword}})
	if err != nil || started.Run == nil {
		t.Fatalf("start %+v %v", started, err)
	}
	for _, archive := range []bool{true, false} {
		if _, err := projectarchive.Set(ctx, db, "w", "p", archive); err != nil {
			t.Fatal(err)
		}
	}
	run, err := r.ProcessGraphBatch(ctx, graph.ProcessGraphBatchArgs{Input: graph.ProcessGraphBatchInput{ProjectId: "p", RunId: started.Run.ID, Revision: started.Run.Revision}})
	if err != nil || run.Status != "stale" || len(fake.started) != 0 {
		t.Fatalf("batch resumed: %+v %v calls=%d", run, err, len(fake.started))
	}
}
