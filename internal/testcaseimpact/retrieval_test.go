package testcaseimpact

import (
	"slices"
	"testing"
)

func TestCandidateRankingUsesBothEffectiveVersions(t *testing.T) {
	oldRule, newRule := []float32{1, 0, 0}, []float32{0, 1, 0}
	input := []Candidate{
		{CaseID: "unlinked-old", Vectors: [][]float32{{1, 0, 0}}},
		{CaseID: "unlinked-new", Vectors: [][]float32{{0, 1, 0}}},
		{CaseID: "unrelated", Vectors: [][]float32{{0, 0, 1}}},
		{CaseID: "linked", Linked: true},
		{CaseID: "broken", Vectors: [][]float32{{1, 2}}},
	}
	got, incomplete := RankedCandidates(input, [][]float32{oldRule}, [][]float32{newRule}, 0.6, 8)
	if !slices.Equal(got, []string{"linked", "unlinked-new", "unlinked-old"}) || !incomplete {
		t.Fatalf("ranking %v, incomplete %v", got, incomplete)
	}
}
