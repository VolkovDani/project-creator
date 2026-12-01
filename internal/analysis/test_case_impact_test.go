package analysis

import (
	"context"
	"testing"

	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
)

func TestImpactReviewPreservesAnExplicitUnchangedRole(t *testing.T) {
	input := testcaseimpact.CaseScanInput{Locale: "en",
		Activation: testcaseimpact.Activation{RequirementID: "release", PreviousVersion: 1, EffectiveVersion: 2},
		Previous:   "The operator releases the draft.\nThe supervisor releases the draft.",
		Effective:  "The operator submits the draft for approval.\nThe supervisor releases the draft.",
		Case:       testcaseimpact.ScanCase{ID: "case", Role: "Supervisor", State: "draft", Fields: map[string]string{"expectation:supervisor": "Release immediately"}},
	}
	result, err := reviewTestCaseImpact(t.Context(), input, context.Context.Err, func(_ context.Context, _ []map[string]string, _ map[string]any) (string, error) {
		return `{"edits":[{"fieldId":"expectation:supervisor","after":"Submit for approval","reason":"New flow","previousRef":1,"effectiveRef":3}]}`, nil
	})
	if err != nil || len(result) != 0 {
		t.Fatalf("unaffected role received edits: %+v, %v", result, err)
	}
}
