package testcaseimpact

import "testing"

func TestApprovalPreservesConcurrentEditsAndRetries(t *testing.T) {
	proposal := Proposal{CaseID: "operator", CaseRevision: 4, FieldID: "expectation:release", Before: "Release immediately", After: "Submit for approval",
		Activation: Activation{RequirementID: "release", PreviousVersion: 1, EffectiveVersion: 2, Revision: 2}}
	saved := Snapshot{CaseID: "operator", CaseRevision: 4, FieldID: proposal.FieldID, Text: proposal.Before, Activation: proposal.Activation}
	for _, tc := range []struct {
		name     string
		previous Decision
		request  Decision
		snapshot Snapshot
		want     Outcome
	}{
		{"apply", "", Approve, saved, Applied},
		{"reject", "", Reject, saved, Rejected},
		{"retry after success", Approve, Approve, Snapshot{}, Applied},
		{"cannot reverse rejection", Reject, Approve, saved, AlreadyDecided},
		{"new case revision", "", Approve, Snapshot{CaseID: saved.CaseID, CaseRevision: 5, FieldID: saved.FieldID, Text: saved.Text, Activation: saved.Activation}, StaleCase},
		{"new active source", "", Approve, Snapshot{CaseID: saved.CaseID, CaseRevision: saved.CaseRevision, FieldID: saved.FieldID, Text: saved.Text, Activation: Activation{RequirementID: "release", PreviousVersion: 2, EffectiveVersion: 3, Revision: 3}}, StaleSource},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := EvaluateDecision(proposal, tc.previous, tc.request, tc.snapshot); got != tc.want {
				t.Errorf("outcome=%q, want %q", got, tc.want)
			}
		})
	}
}
