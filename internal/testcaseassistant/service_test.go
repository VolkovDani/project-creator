package testcaseassistant

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubBasis struct {
	basis Basis
	err   error
}

func (s *stubBasis) Load(context.Context, Request) (Basis, error) {
	return s.basis, s.err
}

type stubModel struct {
	calls    int
	generate func() Result
}

func (*stubModel) TestCaseAssistantProfile() string { return "fixture-model" }
func (m *stubModel) GenerateTestCaseAssistance(context.Context, ModelInput) (Result, error) {
	m.calls++
	return m.generate(), nil
}

type stubCache map[string]Result

func (s stubCache) Get(_ context.Context, _ Scope, key string) (Result, bool, error) {
	result, ok := s[key]
	return result, ok, nil
}
func (s stubCache) Save(_ context.Context, _ Scope, key string, result Result) error {
	s[key] = result
	return nil
}

func TestAssistantChecksAccessAndEffectiveBasisBeforeServingCachedOrNewResults(t *testing.T) {
	ctx := context.Background()
	reader := &stubBasis{basis: Basis{
		Sources: []Snapshot{{"rule", 2, "Submit for approval."}},
		Fields:  map[string]string{"old": "Releases immediately"},
	}}
	model := &stubModel{generate: func() Result {
		return Result{Review: &Report{Findings: []Finding{{
			Status: Discrepancy, FieldID: "old", FieldQuote: "Releases immediately", Proposal: "Submit for approval",
			Citations: []Citation{{"rule", 2, 0, 20, "Submit for approval."}},
		}}}}
	}}
	cache := stubCache{}
	s := New(reader, model, cache)
	request := Request{Workspace: "a", ProjectID: "p", CaseID: "c", Locale: "en", Mode: ReviewMode}
	if _, err := s.Run(ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(ctx, request); err != nil || model.calls != 1 {
		t.Fatalf("cache calls=%d, error=%v", model.calls, err)
	}
	reader.err = errors.New("access revoked")
	if _, err := s.Run(ctx, request); err == nil || model.calls != 1 {
		t.Fatalf("unauthorized result: calls=%d, error=%v", model.calls, err)
	}

	reader.err = nil
	target := request
	target.CaseID = "another-case"
	model.generate = func() Result {
		reader.basis.Sources = []Snapshot{{"rule", 3, "Must obtain two approvals."}}
		return Result{Review: &Report{Findings: []Finding{{
			Status: Discrepancy, FieldID: "old", FieldQuote: "Releases immediately", Proposal: "Submit for approval",
			Citations: []Citation{{"rule", 2, 0, 20, "Submit for approval."}},
		}}}}
	}
	if _, err := s.Run(ctx, target); !errors.Is(err, ErrBasisChanged) || len(cache) != 1 {
		t.Fatalf("changed basis: cache size=%d, error=%v", len(cache), err)
	}
}

func TestReviewReportsUnknownEffectiveRevisionWithoutInference(t *testing.T) {
	reader := &stubBasis{basis: Basis{
		Fields: map[string]string{
			"action:one":      "Submit",
			"expectation:one": "Released",
		},
		Unresolved: []SourceRevision{{RequirementID: "rule", Version: 2}},
	}}
	model := &stubModel{generate: func() Result { t.Fatal("called model without effective evidence"); return Result{} }}
	service := New(reader, model, stubCache{})
	result, err := service.Run(t.Context(), Request{Workspace: "w", ProjectID: "p", CaseID: "case", Locale: "en", Mode: ReviewMode})
	if err != nil || result.Review == nil || len(result.Review.Findings) != 1 {
		t.Fatalf("review: %+v, %v", result, err)
	}
	finding := result.Review.Findings[0]
	if finding.Status != UnknownCurrency || finding.FieldID != "expectation:one" ||
		finding.QuestionKey != "testAssistant.ownerCurrencyQuestion" || !strings.Contains(finding.QuestionDetails, "rule (v2)") || len(finding.Citations) != 0 {
		t.Fatalf("unexpected finding: %+v", finding)
	}
}
