package testcaseassistant

import "testing"

func TestDraftRequiresEvidenceOrQuestionForEachExpectation(t *testing.T) {
	sources := []Snapshot{{"rule", 2, "Submit for approval."}}
	draft := Draft{Title: "Draft release", Role: "Operator", InitialState: "Draft",
		Steps: []DraftStep{
			{Action: "Submit request", Expectation: "Pending approval", Citations: []Citation{{"rule", 2, 0, 20, "Submit for approval."}}},
			{Action: "Check notifications", Expectation: "Recipient is notified", Question: "Is there a notification and what triggers it?"},
		}}
	if err := ValidateDraft(draft, sources); err != nil {
		t.Fatal(err)
	}
	draft.PassCriteria = []string{"Recipient is notified"}
	if ValidateDraft(draft, sources) == nil {
		t.Fatal("accepted pass criterion based on an unresolved expectation")
	}
	draft.PassCriteria = []string{"Pending approval"}

	draft.Steps[1].Question = ""
	if ValidateDraft(draft, sources) == nil {
		t.Fatal("accepted an expectation with no citation or question")
	}
	draft.Steps[1].Question = "Is there a notification?"
	draft.Steps[0].Citations[0].Version = 1
	if ValidateDraft(draft, sources) == nil {
		t.Fatal("accepted a citation to an ineffective revision")
	}
}
