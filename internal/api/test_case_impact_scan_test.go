package api

import (
	"context"
	"fmt"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
)

type testImpactModel struct {
	apiSummaryGenerator
	calls int
}

func (*testImpactModel) TestCaseImpactProfile() string { return "fixture-impact" }
func (m *testImpactModel) ReviewTestCaseImpact(_ context.Context, input testcaseimpact.CaseScanInput) ([]testcaseimpact.ModelEdit, error) {
	m.calls++
	if input.Activation.PreviousVersion != 1 || input.Activation.EffectiveVersion != 2 || input.Case.ID != "operator" {
		return nil, fmt.Errorf("unexpected impact input: %+v", input)
	}
	return []testcaseimpact.ModelEdit{{
		FieldID: "expectation:release", Before: "Release now", After: "Submit for approval", Reason: "Rule changed",
		Citations: []testcaseimpact.Citation{
			{RequirementID: "release", Version: 1, Start: 2, End: 13, Quote: "Release now"},
			{RequirementID: "release", Version: 2, Start: 2, End: 21, Quote: "Submit for approval"},
		},
	}}, nil
}

func TestImpactScanAndApprovalThroughGraphQL(t *testing.T) {
	provider := &testImpactModel{apiSummaryGenerator: apiSummaryGenerator{text: func(source analysis.Source) string { return source.Text }}}
	server, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"}, Config{
		Summarizer: provider, DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	_, err = server.db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now');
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
			 '[{"ID":"release","Action":"Release request","ExpectedOutcome":"Release now","Evidence":[]}]',
			 '[{"ID":"submitted","Text":"Visible immediately"}]');
		INSERT INTO test_case_coverage(workspace,project_id,case_id,requirement_id) VALUES('a','p','operator','release');`)
	if err != nil {
		t.Fatal(err)
	}
	start := `mutation{startTestCaseImpact(projectId:"p",requirementId:"release",locale:"en"){status report{id examined{id} candidates{id} edits{id before after}}}}`
	if got := summaryRequest(t, server, "token-b", start); got["errors"] == nil || provider.calls != 0 {
		t.Fatalf("cross-workspace scan: %+v", got)
	}
	started := summaryRequest(t, server, "token-a", start)
	if started["errors"] != nil {
		t.Fatal(started)
	}
	payload := started["data"].(map[string]any)["startTestCaseImpact"].(map[string]any)
	if payload["status"] != "ready" || provider.calls != 1 {
		t.Fatal(started)
	}
	report := payload["report"].(map[string]any)
	edits := report["edits"].([]any)
	if len(edits) != 1 || len(report["examined"].([]any)) != 1 || len(report["candidates"].([]any)) != 1 {
		t.Fatalf("unexpected report: %v", report)
	}
	approve := fmt.Sprintf(`mutation{decideTestCaseImpactEdit(projectId:"p", reportId:%q, editId:%q, decision:APPROVE){status}}`,
		report["id"], edits[0].(map[string]any)["id"])
	for i := 0; i < 2; i++ {
		approved := summaryRequest(t, server, "token-a", approve)
		if approved["errors"] != nil || approved["data"].(map[string]any)["decideTestCaseImpactEdit"].(map[string]any)["status"] != "applied" {
			t.Fatal(approved)
		}
	}
	var revision int
	if err := server.db.QueryRow("SELECT revision FROM test_cases WHERE id='operator'").Scan(&revision); err != nil || revision != 5 {
		t.Fatalf("revision %d: %v", revision, err)
	}
}
