package analysis

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
)

func TestTestCaseImpactLocalEvaluation(t *testing.T) {
	url := os.Getenv("TEST_CASE_IMPACT_SMOKE_URL")
	if url == "" {
		t.Skip("set TEST_CASE_IMPACT_SMOKE_URL, TEST_CASE_IMPACT_SMOKE_MODEL and TEST_CASE_IMPACT_SMOKE_DIGEST")
	}
	model, err := NewOllama(url, os.Getenv("TEST_CASE_IMPACT_SMOKE_MODEL"), os.Getenv("TEST_CASE_IMPACT_SMOKE_DIGEST"))
	if err != nil {
		t.Fatal(err)
	}
	var impact struct {
		Cases []struct {
			ID, FieldID, Role, State, Preconditions, Before, Status string
			Revision                                                int
		}
	}
	var sources struct {
		Sources []struct {
			ID, Text string
			Version  int
		}
	}
	readImpactFixture(t, "../testcaseimpact/testdata/release-impact.json", &impact)
	readImpactFixture(t, "../testcaseassistant/testdata/release-rules.json", &sources)
	var previous, effective string
	for _, source := range sources.Sources {
		if source.ID != "release" {
			continue
		}
		if source.Version == 1 {
			previous = source.Text
		} else if source.Version == 2 {
			effective = source.Text
		}
	}
	if previous == "" || effective == "" || len(impact.Cases) != 4 {
		t.Fatal("missing fixed impact fixture")
	}
	t.Logf("profile=%s cases=%d", model.TestCaseImpactProfile(), len(impact.Cases))
	for _, item := range impact.Cases {
		t.Run(item.ID, func(t *testing.T) {
			input := testcaseimpact.CaseScanInput{Locale: "en",
				Activation: testcaseimpact.Activation{RequirementID: "release", PreviousVersion: 1, EffectiveVersion: 2, Revision: 2},
				Previous:   previous, Effective: effective,
				Case: testcaseimpact.ScanCase{ID: item.ID, Revision: item.Revision, Title: item.ID, Role: item.Role, State: item.State,
					Preconditions: item.Preconditions, Fields: map[string]string{item.FieldID: item.Before}},
			}
			edits, err := model.ReviewTestCaseImpact(t.Context(), input)
			if err != nil {
				t.Fatalf("generation or schema validation: %v", err)
			}
			if item.Status != "affected" {
				if len(edits) != 0 {
					t.Errorf("false positive on %s: %+v", item.Status, edits)
				}
				return
			}
			if len(edits) != 1 {
				t.Fatalf("missed affected case: got %d edits", len(edits))
			}
			edit := edits[0]
			if edit.FieldID != item.FieldID || edit.Before != item.Before || !strings.Contains(strings.ToLower(edit.After), "approval") {
				t.Errorf("unsupported replacement: %+v", edit)
			}
			versions := map[int]bool{}
			for _, cite := range edit.Citations {
				if cite.RequirementID != "release" || !strings.Contains(cite.Quote, "the operator") || !strings.Contains(cite.Quote, "draft request") {
					t.Errorf("wrong-source citation: %+v", cite)
				}
				versions[cite.Version] = true
			}
			if !versions[1] || !versions[2] {
				t.Errorf("missing old/new citation: %+v", edit.Citations)
			}
		})
	}
}

func readImpactFixture(t *testing.T, path string, target any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}
