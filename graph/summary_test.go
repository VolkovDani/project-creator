package graph

import (
	"testing"

	"github.com/VolkovDani/project-creator/internal/summary"
)

func TestSummaryUsesOriginal(t *testing.T) {
	for _, tc := range []struct {
		provenance string
		want       bool
	}{
		{`{"kind":"source","reason":"below_threshold"}`, true},
		{`{"kind":"source","reason":"material_omission"}`, true},
		{`{"model":"local","revision":"1"}`, false},
		{"legacy", false},
	} {
		if got := summaryState(summary.State{Provenance: tc.provenance}).UsesOriginal; got != tc.want {
			t.Errorf("provenance %q: usesOriginal = %v, want %v", tc.provenance, got, tc.want)
		}
	}
}
