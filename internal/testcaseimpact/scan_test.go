package testcaseimpact

import "testing"

func TestImpactRejectsUnchangedSourcePassages(t *testing.T) {
	activation := Activation{RequirementID: "release", PreviousVersion: 1, EffectiveVersion: 2, Revision: 2}
	input := CaseScanInput{Activation: activation, Previous: "Supervisor releases. Operator releases.", Effective: "Supervisor releases. Operator submits.",
		Case: ScanCase{ID: "c", Revision: 2, Role: "operator", State: "draft", Fields: map[string]string{"criterion:one": "Operator releases."}}}
	proposal := ModelEdit{FieldID: "criterion:one", Before: "Operator releases.", After: "Operator submits.", Reason: "New approval flow", Citations: []Citation{
		{RequirementID: "release", Version: 1, Start: 21, End: 39, Quote: "Operator releases."},
		{RequirementID: "release", Version: 2, Start: 21, End: 38, Quote: "Operator submits."},
	}}
	if _, err := validatedEdit(input, proposal); err != nil {
		t.Fatal(err)
	}
	proposal.Citations[0] = Citation{RequirementID: "release", Version: 1, Start: 0, End: 20, Quote: "Supervisor releases."}
	if _, err := validatedEdit(input, proposal); err == nil {
		t.Fatal("accepted a replacement based on an unchanged previous passage")
	}
}
