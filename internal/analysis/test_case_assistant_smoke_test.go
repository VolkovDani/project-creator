package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/testcaseassistant"
)

type testCaseEvaluationFixture struct {
	Sources []struct {
		ID       string
		Version  int
		Text     string
		Passages []struct {
			ID         string
			Start, End int
			Quote      string
		}
	}
	Scenarios []testCaseEvaluationScenario
}

type testCaseEvaluationScenario struct {
	ID         string
	Mode       testcaseassistant.Mode
	Behavior   string
	Effective  map[string]int
	Unresolved []struct {
		ID      string
		Version int
	}
	Condition  testcaseassistant.CaseContext
	Conditions map[string]testcaseassistant.CaseContext
	Fields     map[string]string
	Findings   []testCaseExpectedFinding
	Unaffected []string
}

type testCaseExpectedFinding struct {
	Status                testcaseassistant.Status
	FieldID, OtherFieldID string
	Expected, Question    string
	Citations             []string
}

// TestTestCaseAssistantLocalEvaluation sends only the checked-in synthetic
// fixture to an explicitly selected loopback Ollama with a pinned digest.
func TestTestCaseAssistantLocalEvaluation(t *testing.T) {
	base := os.Getenv("TEST_CASE_ASSISTANT_SMOKE_URL")
	if base == "" {
		t.Skip("set TEST_CASE_ASSISTANT_SMOKE_URL, TEST_CASE_ASSISTANT_SMOKE_MODEL and TEST_CASE_ASSISTANT_SMOKE_DIGEST")
	}
	address, err := url.Parse(base)
	if err != nil || address.Hostname() != "localhost" && !net.ParseIP(address.Hostname()).IsLoopback() {
		t.Fatal("test case evaluation requires a loopback Ollama endpoint")
	}
	model, err := NewSummaryOllamaWithLanguages(base, os.Getenv("TEST_CASE_ASSISTANT_SMOKE_MODEL"), os.Getenv("TEST_CASE_ASSISTANT_SMOKE_DIGEST"), "en")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testcaseassistant/testdata/release-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite testCaseEvaluationFixture
	if err := json.Unmarshal(data, &suite); err != nil || len(suite.Scenarios) == 0 {
		t.Fatalf("invalid evaluation fixture: %v", err)
	}
	t.Logf("Ollama model=%s digest=%s adapterProfile=%s", model.runtime.model, model.runtime.digest, model.TestCaseAssistantProfile())
	for _, scenario := range suite.Scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			basis := testcaseassistant.Basis{Case: &scenario.Condition, Fields: make(map[string]string)}
			for id, field := range scenario.Fields {
				if condition, ok := scenario.Conditions[id]; ok {
					field = fmt.Sprintf("Role: %s. Object state: %s. %s", condition.Role, condition.State, field)
				}
				kind := "expectation:"
				if strings.HasSuffix(id, "-criterion") {
					kind = "criterion:"
				}
				basis.Fields[kind+id] = field
			}
			for _, source := range scenario.Unresolved {
				basis.Unresolved = append(basis.Unresolved, testcaseassistant.SourceRevision{RequirementID: source.ID, Version: source.Version})
			}
			passages := make(map[testcaseassistant.Citation]string)
			for _, source := range suite.Sources {
				if scenario.Effective[source.ID] != source.Version {
					continue
				}
				basis.Sources = append(basis.Sources, testcaseassistant.Snapshot{RequirementID: source.ID, Version: source.Version, Text: source.Text})
				for _, passage := range source.Passages {
					passages[testcaseassistant.Citation{RequirementID: source.ID, Version: source.Version,
						Start: passage.Start, End: passage.End, Quote: passage.Quote}] = passage.ID
				}
			}
			if scenario.Mode == testcaseassistant.DraftMode && len(basis.Sources) == 1 {
				source := basis.Sources[0]
				basis.Selected = &testcaseassistant.SourceRevision{RequirementID: source.RequirementID, Version: source.Version}
			}
			input := testcaseassistant.ModelInput{Mode: scenario.Mode, Locale: "en", Behavior: scenario.Behavior, Basis: basis}
			result, err := generateTestCaseAssistance(t.Context(), input, model.verify,
				func(ctx context.Context, messages []map[string]string, schema map[string]any) (string, error) {
					content, err := model.complete(ctx, messages, schema)
					// This output contains only the synthetic phrases from the fixture.
					t.Logf("model output=%s", content)
					return content, err
				})
			if err != nil {
				t.Fatalf("proposal rejected: %v", err)
			}
			if result.Draft != nil {
				evaluateTestCaseDraft(t, scenario, result.Draft, passages)
			} else {
				for i := range result.Review.Findings {
					finding := &result.Review.Findings[i]
					finding.FieldID = strings.TrimPrefix(strings.TrimPrefix(finding.FieldID, "expectation:"), "criterion:")
					finding.OtherFieldID = strings.TrimPrefix(finding.OtherFieldID, "expectation:")
				}
				evaluateTestCaseReview(t, scenario, result.Review, passages)
			}
		})
	}
}

func evaluationReferences(citations []testcaseassistant.Citation, passages map[testcaseassistant.Citation]string) []string {
	ids := make([]string, 0, len(citations))
	for _, citation := range citations {
		if id, ok := passages[citation]; ok {
			ids = append(ids, id)
		} else {
			ids = append(ids, fmt.Sprintf("unexpected %s-v%d[%d:%d]", citation.RequirementID, citation.Version, citation.Start, citation.End))
		}
	}
	slices.Sort(ids)
	return ids
}

func evaluateTestCaseDraft(t *testing.T, scenario testCaseEvaluationScenario, draft *testcaseassistant.Draft, passages map[testcaseassistant.Citation]string) {
	t.Helper()
	if len(scenario.Findings) != 1 || scenario.Findings[0].Expected == "" {
		t.Fatal("draft evaluation fixture is missing its expected outcome")
	}
	wanted := scenario.Findings[0]
	wantedRefs := slices.Clone(wanted.Citations)
	slices.Sort(wantedRefs)
	match := false
	for _, step := range draft.Steps {
		got := evaluationReferences(step.Citations, passages)
		if len(got) == 0 {
			continue
		}
		if !slices.Equal(got, wantedRefs) {
			t.Errorf("wrong citations for %q: got %v, want %v", step.Expectation, got, wantedRefs)
		} else if !matchesFixtureOutcome(step.Expectation, wanted.Expected) {
			t.Errorf("unsupported outcome %q for passage %v", step.Expectation, got)
		} else {
			match = true
		}
	}
	if !match {
		t.Errorf("missing a grounded draft step for %q", wanted.Expected)
	}
	if !strings.EqualFold(draft.Role, scenario.Condition.Role) || !strings.Contains(strings.ToLower(draft.InitialState), scenario.Condition.State) {
		t.Errorf("wrong role or object state: role=%q state=%q", draft.Role, draft.InitialState)
	}
}

func evaluateTestCaseReview(t *testing.T, scenario testCaseEvaluationScenario, report *testcaseassistant.Report, passages map[testcaseassistant.Citation]string) {
	t.Helper()
	if report == nil {
		t.Fatal("missing review")
	}
	for _, want := range scenario.Findings {
		matched := false
		for _, got := range report.Findings {
			if got.FieldID != want.FieldID || got.Status != want.Status {
				continue
			}
			matched = true
			if got.OtherFieldID != want.OtherFieldID {
				t.Errorf("finding %s: second field = %q, want %q", want.FieldID, got.OtherFieldID, want.OtherFieldID)
			}
			ids := evaluationReferences(got.Citations, passages)
			wantedRefs := slices.Clone(want.Citations)
			slices.Sort(wantedRefs)
			if !slices.Equal(ids, wantedRefs) {
				t.Errorf("finding %s: wrong citations %v, want %v", want.FieldID, ids, wantedRefs)
			}
			if want.Expected != "" && !matchesFixtureOutcome(got.Proposal, want.Expected) {
				t.Errorf("finding %s: unsupported correction %q, want %q", want.FieldID, got.Proposal, want.Expected)
			}
		}
		if !matched {
			t.Errorf("missing %s finding for %s", want.Status, want.FieldID)
		}
	}
	for _, got := range report.Findings {
		if slices.Contains(scenario.Unaffected, got.FieldID) && got.Status != testcaseassistant.Supported {
			t.Errorf("finding %s changes an unaffected field: %s", got.FieldID, got.Status)
		}
		matched := slices.ContainsFunc(scenario.Findings, func(want testCaseExpectedFinding) bool {
			if want.FieldID == got.FieldID && want.Status == got.Status {
				return true
			}
			if got.Status == testcaseassistant.Supported && want.OtherFieldID == got.FieldID {
				wantedRefs := slices.Clone(want.Citations)
				slices.Sort(wantedRefs)
				return slices.Equal(wantedRefs, evaluationReferences(got.Citations, passages))
			}
			return false
		})
		if !matched {
			t.Errorf("unsupported or wrongly cited finding %s for %s", got.Status, got.FieldID)
		}
	}
}

// The fixture's sole proposed wording concerns submission for approval.
// Inspect raw synthetic output alongside this lexical smoke signal.
func matchesFixtureOutcome(text, expected string) bool {
	actual := strings.ToLower(text)
	return strings.EqualFold(text, expected) ||
		strings.Contains(actual, "submit") && strings.Contains(actual, "approval") &&
			!strings.Contains(actual, "not submit")
}
