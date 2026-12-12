package gitlabreview

import (
	"testing"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
)

func TestCompareSplitsAndRetainsOnlyNewRules(t *testing.T) {
	in := analysis.GitLabInput{Requirements: []analysis.Source{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}}}
	extracted := 0
	result, err := compare(in, func(batch analysis.GitLabInput) (analysis.GitLabResult, error) {
		if !batch.CompareOnly {
			extracted++
			return analysis.GitLabResult{Proposals: []analysis.GitLabProposal{{Text: "new"}, {Text: "duplicate"}}}, nil
		}
		if len(batch.Requirements) > 2 {
			return analysis.GitLabResult{}, analysis.ErrGitLabBatchTooLarge
		}
		if len(batch.Candidates) != 2 {
			t.Fatal(batch)
		}
		if batch.Requirements[0].ID == "e" {
			return analysis.GitLabResult{Covered: []int{1}}, nil
		}
		return analysis.GitLabResult{Conflicts: []analysis.GitLabConflict{{RequirementID: batch.Requirements[0].ID}}}, nil
	})
	if err != nil || extracted != 1 || len(result.Conflicts) != 2 || len(result.Proposals) != 1 || result.Proposals[0].Text != "new" {
		t.Fatal(result, err)
	}
}

func TestScheduledTimeUsesUTCDateAndMinute(t *testing.T) {
	for _, tc := range []struct{ instant, at, want string }{
		{"2026-01-01T00:59:59+01:00", "00:00", ""},
		{"2026-01-01T01:00:00+01:00", "00:00", "2026-01-01"},
		{"2026-06-30T20:00:59-04:00", "00:00", "2026-07-01"},
		{"2026-07-01T00:01:00Z", "00:00", ""},
		{"2026-07-01T01:45:00+02:00", "23:45", "2026-06-30"},
	} {
		now, err := time.Parse(time.RFC3339, tc.instant)
		if err != nil {
			t.Fatal(err)
		}
		if got := scheduledDay(now, tc.at); got != tc.want {
			t.Errorf("%s at %s got %s want %s", tc.instant, tc.at, got, tc.want)
		}
	}
}
