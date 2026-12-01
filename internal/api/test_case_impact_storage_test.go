package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/storage"
	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
)

func TestImpactReportDecisionsPersistAndApplyOneField(t *testing.T) {
	db, err := storage.Open(testDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	_, err = db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now'),('q','a','Q','G','','now','now');
		INSERT INTO requirements VALUES('release','a','p','😀 Release now',1,'then','then');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
			VALUES('release','a','p',1,1,'business_rule','statement','confirmed','user','2');
		UPDATE requirements SET version=2,text='😀 Submit for approval' WHERE id='release';
		INSERT INTO requirement_text_revisions(requirement_id,version,text,created_at)
			VALUES('release',2,'😀 Submit for approval','now');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version)
			VALUES('release','a','p',2,2,'business_rule','statement','confirmed','user','2');
		INSERT INTO requirement_effective_revisions(workspace,project_id,requirement_id,version,classification_revision,activation_revision)
			VALUES('a','p','release',2,2,2);
		INSERT INTO requirement_effective_revision_history(workspace,project_id,requirement_id,version,classification_revision,activation_revision,previous_version,previous_classification_revision)
			VALUES('a','p','release',2,2,2,1,1);
		INSERT INTO test_cases(workspace,project_id,id,revision,title,product_role,initial_state,preconditions,steps,pass_criteria) VALUES
			('a','p','operator',4,'Release','Operator','Draft','Assigned',
			 '[{"ID":"release","Action":"Release request","ExpectedOutcome":"Release now","Evidence":[{"RequirementID":"release","Version":1,"Start":2,"End":13}]},{"ID":"supervisor","Action":"Release request","ExpectedOutcome":"Release now"}]',
			 '[{"ID":"submitted","Text":"Visible immediately"},{"ID":"notification","Text":"No notification"}]');`)
	if err != nil {
		t.Fatal(err)
	}
	store := testcaseimpact.NewStore(db, testcaseimpact.StoredCaseEditor{})
	scope := testcaseimpact.Scope{Workspace: "a", ProjectID: "p"}
	basis := testcaseimpact.Activation{RequirementID: "release", PreviousVersion: 1, EffectiveVersion: 2, Revision: 2}
	citations := []testcaseimpact.Citation{
		{RequirementID: "release", Version: 1, Start: 2, End: 13, Quote: "Release now"},
		{RequirementID: "release", Version: 2, Start: 2, End: 21, Quote: "Submit for approval"},
	}
	edit := func(field, before, after string) testcaseimpact.Edit {
		return testcaseimpact.Edit{
			Proposal:  testcaseimpact.Proposal{CaseID: "operator", CaseRevision: 4, FieldID: field, Before: before, After: after, Activation: basis, Citations: citations},
			CaseTitle: "Release", Role: "Operator", State: "Draft", Preconditions: "Assigned", Reason: "Change to the operator branch.",
		}
	}
	makeReport := func(edits ...testcaseimpact.Edit) testcaseimpact.Report {
		return testcaseimpact.Report{
			Activation: basis, Incomplete: true, GeneratorProfile: "local:stub", EmbeddingProfile: "stub", PromptVersion: "1",
			Examined: []testcaseimpact.CaseSummary{{ID: "operator", Title: "Release"}}, Candidates: []testcaseimpact.CaseSummary{{ID: "semantic", Title: "Similar case"}},
			Edits: edits,
		}
	}
	invalid := edit("expectation:release", "Release now", "Submit for approval")
	invalid.Citations = append([]testcaseimpact.Citation(nil), invalid.Citations...)
	invalid.Citations[1].Start = 3
	if _, err := store.SaveReport(ctx, scope, makeReport(invalid)); !errors.Is(err, testcaseimpact.ErrInvalidReport) {
		t.Fatalf("mismatched quote accepted: %v", err)
	}
	tooLong := edit("expectation:release", "Release now", strings.Repeat("😀", 4001))
	if _, err := store.SaveReport(ctx, scope, makeReport(tooLong)); !errors.Is(err, testcaseimpact.ErrInvalidReport) {
		t.Fatalf("oversized expectation stored in report: %v", err)
	}
	report, err := store.SaveReport(ctx, scope, makeReport(
		edit("expectation:release", "Release now", "Submit for approval"),
		edit("criterion:submitted", "Visible immediately", "Reviewer sees a pending request"),
		edit("criterion:notification", "No notification", "An email is sent"),
	))
	if err != nil {
		t.Fatal(err)
	}
	for _, unauthorized := range []testcaseimpact.Scope{{Workspace: "b", ProjectID: "p"}, {Workspace: "a", ProjectID: "q"}} {
		if got, err := store.GetReport(ctx, unauthorized, report.ID); err != nil || got != nil {
			t.Fatalf("report leaked: %#v %v", got, err)
		}
		if _, err := store.Decide(ctx, unauthorized, report.ID, report.Edits[0].ID, testcaseimpact.Approve); !errors.Is(err, testcaseimpact.ErrUnavailable) {
			t.Fatalf("unauthorized approval: %v", err)
		}
	}
	decide := func(index int, decision testcaseimpact.Decision, want testcaseimpact.Outcome) {
		t.Helper()
		got, err := store.Decide(ctx, scope, report.ID, report.Edits[index].ID, decision)
		if err != nil || got != want {
			t.Fatalf("decision %s: %v %v", decision, got, err)
		}
	}
	decide(0, testcaseimpact.Approve, testcaseimpact.Applied)
	decide(0, testcaseimpact.Approve, testcaseimpact.Applied)
	decide(2, testcaseimpact.Reject, testcaseimpact.Rejected)
	decide(1, testcaseimpact.Approve, testcaseimpact.Applied)
	decide(2, testcaseimpact.Approve, testcaseimpact.AlreadyDecided)

	var revision, citationVersion, events int
	var expected, supervisor, criterion, rejected string
	err = db.QueryRow(`SELECT revision,steps->0->>'ExpectedOutcome',(steps->0->'Evidence'->0->>'Version')::int,
			steps->1->>'ExpectedOutcome',pass_criteria->0->>'Text',pass_criteria->1->>'Text'
		FROM test_cases WHERE workspace='a' AND project_id='p' AND id='operator'`).
		Scan(&revision, &expected, &citationVersion, &supervisor, &criterion, &rejected)
	if err != nil || revision != 6 || expected != "Submit for approval" || citationVersion != 2 || supervisor != "Release now" ||
		criterion != "Reviewer sees a pending request" || rejected != "No notification" {
		t.Fatalf("saved case revision=%d outcome=%q evidence=%d supervisor=%q criterion=%q rejected=%q err=%v",
			revision, expected, citationVersion, supervisor, criterion, rejected, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM cache_events WHERE workspace='a' AND 'project:p:test-case-impact'=ANY(keys)`).Scan(&events); err != nil || events != 4 {
		t.Fatalf("impact event count %d: %v", events, err)
	}
	loaded, err := store.GetReport(ctx, scope, report.ID)
	if err != nil || loaded == nil || !loaded.Incomplete || len(loaded.Examined) != 1 || len(loaded.Candidates) != 1 ||
		len(loaded.Edits) != 3 || loaded.Edits[0].Decision != testcaseimpact.Approve || loaded.Edits[1].Decision != testcaseimpact.Approve ||
		loaded.Edits[2].Decision != testcaseimpact.Reject || loaded.Edits[0].CaseRevision != 4 || loaded.GeneratorProfile != "local:stub" {
		t.Fatalf("saved report %#v: %v", loaded, err)
	}
	cachedRequest := makeReport()
	cachedRequest.CacheKey = "snapshot-key"
	cachedRequest.Incomplete = false
	cached, err := store.SaveReport(ctx, scope, cachedRequest)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := store.SaveReport(ctx, scope, cachedRequest); err != nil || second.ID != cached.ID {
		t.Fatalf("identical complete report was not reused: %#v %v", second, err)
	}
	if hit, err := store.LookupReport(ctx, scope, cachedRequest.CacheKey, 0); err != nil || hit == nil || hit.ID != cached.ID {
		t.Fatalf("missing cache hit: %#v %v", hit, err)
	}
	if hit, err := store.LookupReport(ctx, testcaseimpact.Scope{Workspace: "a", ProjectID: "q"}, cachedRequest.CacheKey, 0); err != nil || hit != nil {
		t.Fatalf("cache leak across projects: %#v %v", hit, err)
	}
	if _, err := db.Exec(`UPDATE test_case_impact_reports SET created_at=clock_timestamp()-interval '2 hours' WHERE id=$1`, cached.ID); err != nil {
		t.Fatal(err)
	}
	if hit, err := store.LookupReport(ctx, scope, cachedRequest.CacheKey, time.Hour); err != nil || hit != nil {
		t.Fatalf("expired report reused: %#v %v", hit, err)
	}
	if historical, err := store.GetReport(ctx, scope, cached.ID); err != nil || historical == nil {
		t.Fatalf("expired report unavailable by ID: %#v %v", historical, err)
	}
	if regenerated, err := store.SaveReport(ctx, scope, cachedRequest); err != nil || regenerated.ID == cached.ID {
		t.Fatalf("expired key could not regenerate: %#v %v", regenerated, err)
	}
	incomplete := makeReport()
	incomplete.CacheKey = "recovery-key"
	if _, err := store.SaveReport(ctx, scope, incomplete); err != nil {
		t.Fatal(err)
	}
	if hit, err := store.LookupReport(ctx, scope, incomplete.CacheKey, 0); err != nil || hit != nil {
		t.Fatalf("incomplete report reused: %#v %v", hit, err)
	}

	stale := edit("criterion:notification", "No notification", "An email is sent")
	stale.CaseRevision = revision
	pending := makeReport(stale)
	report, err = store.SaveReport(ctx, scope, pending)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE test_cases SET revision=revision+1,preconditions='Edited by developer' WHERE id='operator'`); err != nil {
		t.Fatal(err)
	}
	decide(0, testcaseimpact.Approve, testcaseimpact.StaleCase)
	if _, err = db.Exec(`UPDATE requirement_effective_revisions SET version=1,classification_revision=1,activation_revision=3 WHERE requirement_id='release';
		INSERT INTO requirement_effective_revision_history(workspace,project_id,requirement_id,version,classification_revision,activation_revision,previous_version,previous_classification_revision)
			VALUES('a','p','release',1,1,3,2,2);`); err != nil {
		t.Fatal(err)
	}
	decide(0, testcaseimpact.Approve, testcaseimpact.StaleSource)
	if _, err := store.SaveReport(ctx, scope, pending); !errors.Is(err, testcaseimpact.ErrStaleReport) {
		t.Fatalf("invalid source snapshot: %v", err)
	}
	var preconditions string
	if err := db.QueryRow(`SELECT preconditions FROM test_cases WHERE id='operator'`).Scan(&preconditions); err != nil || !strings.Contains(preconditions, "developer") {
		t.Fatalf("concurrent edit lost: %q %v", preconditions, err)
	}
}
