package testcaseassistant

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func reviewWithoutEffectiveSources(basis Basis) Result {
	status := MissingEvidence
	key := "testAssistant.ownerEvidenceQuestion"
	var details string
	if len(basis.Unresolved) > 0 {
		status = UnknownCurrency
		key = "testAssistant.ownerCurrencyQuestion"
		candidates := make([]string, 0, len(basis.Unresolved))
		for _, candidate := range basis.Unresolved {
			candidates = append(candidates, fmt.Sprintf("%s (v%d)", candidate.RequirementID, candidate.Version))
		}
		details = strings.Join(candidates, ", ")
	}
	review := &Report{}
	for _, id := range slices.Sorted(maps.Keys(basis.Fields)) {
		if strings.HasPrefix(id, "expectation:") || strings.HasPrefix(id, "criterion:") {
			review.Findings = append(review.Findings, Finding{FieldID: id, FieldQuote: basis.Fields[id], Status: status, QuestionKey: key, QuestionDetails: details})
		}
	}
	return Result{Review: review, Provenance: PromptVersion + ":source-status"}
}
