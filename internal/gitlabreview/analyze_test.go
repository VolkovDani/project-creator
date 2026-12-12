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

func TestScheduledTimeInBerlin(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for instant, want := range map[string]string{
		"2026-03-29T00:59:30Z": "",
		"2026-03-29T01:00:00Z": "2026-03-29",
		"2026-10-25T00:00:00Z": "2026-10-25",
		"2026-10-25T01:00:00Z": "2026-10-25",
		"2026-12-10T01:00:45Z": "2026-12-10",
		"2026-12-10T01:01:00Z": "",
	} {
		now, _ := time.Parse(time.RFC3339, instant)
		if got := scheduledDay(now.In(zone), "02:00"); got != want {
			t.Errorf("%s got %s want %s", instant, got, want)
		}
	}
}
