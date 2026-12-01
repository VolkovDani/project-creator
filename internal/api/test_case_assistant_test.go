package api

import (
	"context"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/testcaseassistant"
)

type testCaseAssistantStub struct {
	apiSummaryGenerator
	calls int
}

func (*testCaseAssistantStub) TestCaseAssistantProfile() string { return "fixture" }
func (g *testCaseAssistantStub) GenerateTestCaseAssistance(_ context.Context, input testcaseassistant.ModelInput) (testcaseassistant.Result, error) {
	g.calls++
	for _, source := range input.Basis.Sources {
		if source.RequirementID == "r" && source.Version == 1 && source.Text == "📋 Submit for approval." {
			return testcaseassistant.Result{Draft: &testcaseassistant.Draft{
				Title: "Submit", Role: "Operator", InitialState: "Draft",
				Steps: []testcaseassistant.DraftStep{
					{Action: "Submit", Expectation: "Pending approval", Citations: []testcaseassistant.Citation{
						{RequirementID: "r", Version: 1, Start: 2, End: 22, Quote: "Submit for approval."},
					}},
				},
			}}, nil
		}
	}
	return testcaseassistant.Result{}, testcaseassistant.ErrInvalidReport
}

func TestAssistantUsesEffectiveSourceAfterNewerDraft(t *testing.T) {
	provider := &testCaseAssistantStub{apiSummaryGenerator: apiSummaryGenerator{text: func(source analysis.Source) string { return source.Text }}}
	server, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"}, Config{
		Summarizer: provider, DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	_, err = server.db.Exec(`
		INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at)
		VALUES('p','a','A','goal','','now','now'),('outside','b','B','goal','','now','now');
		INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at)
		VALUES('r','a','p','📋 Submit for approval.',1,'now','now');
		INSERT INTO requirement_classifications(workspace,project_id,requirement_id,text_version,revision,status,semantic_type,representation_type,source,rules_version)
		VALUES('a','p','r',1,1,'confirmed','business_rule','statement','user','fixture');
		INSERT INTO requirement_effective_revisions(workspace,project_id,requirement_id,version,classification_revision,activation_revision)
		VALUES('a','p','r',1,1,1);
		UPDATE requirements SET text='Unapproved draft', version=2 WHERE id='r';
		INSERT INTO requirement_text_revisions(requirement_id,version,text,created_at)
		VALUES('r',2,'Unapproved draft','now');
	`)
	if err != nil {
		t.Fatal(err)
	}
	query := `mutation{requestTestCaseAssistance(input:{projectId:"p",requirementId:"r",mode:DRAFT,locale:"en"}){status draft{steps{citations{requirementId version start end quote}}}}}`
	for i := 0; i < 2; i++ {
		result := summaryRequest(t, server, "token-a", query)
		if result["errors"] != nil {
			t.Fatal(result)
		}
		response := result["data"].(map[string]any)["requestTestCaseAssistance"].(map[string]any)
		if response["status"] != "ready" || !strings.Contains(response["draft"].(map[string]any)["steps"].([]any)[0].(map[string]any)["citations"].([]any)[0].(map[string]any)["quote"].(string), "approval") {
			t.Fatal(result)
		}
	}
	denied := summaryRequest(t, server, "token-b", query)
	if denied["errors"] != nil || denied["data"].(map[string]any)["requestTestCaseAssistance"].(map[string]any)["status"] != "unavailable" || provider.calls != 1 {
		t.Fatalf("scope/cache response %+v calls %d", denied, provider.calls)
	}
}
