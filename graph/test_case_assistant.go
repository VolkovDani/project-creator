package graph

import (
	"context"
	"errors"

	"github.com/VolkovDani/project-creator/internal/testcaseassistant"
	graphql "github.com/graph-gophers/graphql-go"
)

type TestCaseAssistanceMode testcaseassistant.Mode

func (TestCaseAssistanceMode) ImplementsGraphQLType(name string) bool {
	return name == "TestCaseAssistanceMode"
}

func (m *TestCaseAssistanceMode) UnmarshalGraphQL(raw any) error {
	switch raw {
	case "DRAFT":
		*m = TestCaseAssistanceMode(testcaseassistant.DraftMode)
	case "REVIEW":
		*m = TestCaseAssistanceMode(testcaseassistant.ReviewMode)
	default:
		return errors.New("invalid test case assistance mode")
	}
	return nil
}

func (r *Resolver) RequestTestCaseAssistance(ctx context.Context, args RequestTestCaseAssistanceArgs) (*TestCaseAssistancePayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	input := args.Input
	request := testcaseassistant.Request{
		Workspace: workspace(ctx), ProjectID: string(input.ProjectId), Locale: input.Locale,
		Mode: testcaseassistant.Mode(input.Mode), CaseID: testCaseID(input.CaseId),
		RequirementID: testCaseID(input.RequirementId),
	}
	if input.Behavior != nil {
		request.Behavior = *input.Behavior
	}
	out := &TestCaseAssistancePayload{Findings: []*TestCaseAssistanceFinding{}}
	result, err := r.TestCaseAssistant.Run(ctx, request)
	switch {
	case errors.Is(err, testcaseassistant.ErrBasisChanged):
		out.Status = "stale"
	case errors.Is(err, testcaseassistant.ErrUnavailable):
		out.Status = "unavailable"
	case errors.Is(err, testcaseassistant.ErrInvalidReport):
		out.Status = "invalid_output"
	case err != nil:
		out.Status = "failed"
	default:
		out.Status = "ready"
		out.Provenance = result.Provenance
		if result.Draft != nil {
			out.Draft = testCaseDraft(*result.Draft)
		}
		if result.Review != nil {
			for _, finding := range result.Review.Findings {
				out.Findings = append(out.Findings, &TestCaseAssistanceFinding{
					Status: string(finding.Status), FieldId: finding.FieldID, FieldQuote: finding.FieldQuote,
					OtherFieldId: finding.OtherFieldID, OtherFieldQuote: finding.OtherFieldQuote,
					Role: finding.Role, State: finding.State, Preconditions: finding.Preconditions,
					Reason: finding.Reason, Proposal: finding.Proposal, Question: finding.Question,
					QuestionKey: finding.QuestionKey, QuestionDetails: finding.QuestionDetails,
					Citations: testCaseAssistanceCitations(finding.Citations),
				})
			}
		}
	}
	return out, nil
}

func testCaseID(value *graphql.ID) string {
	if value == nil {
		return ""
	}
	return string(*value)
}

func testCaseDraft(d testcaseassistant.Draft) *TestCaseDraft {
	result := &TestCaseDraft{
		Title: d.Title, Role: d.Role, InitialState: d.InitialState, Preconditions: d.Preconditions,
		Steps: make([]*TestCaseDraftStep, 0, len(d.Steps)), PassCriteria: append([]string{}, d.PassCriteria...),
	}
	for _, step := range d.Steps {
		result.Steps = append(result.Steps, &TestCaseDraftStep{
			Action: step.Action, Expectation: step.Expectation, Question: step.Question,
			Citations: testCaseAssistanceCitations(step.Citations),
		})
	}
	return result
}

func testCaseAssistanceCitations(values []testcaseassistant.Citation) []*TestCaseAssistanceCitation {
	out := make([]*TestCaseAssistanceCitation, 0, len(values))
	for _, cite := range values {
		out = append(out, &TestCaseAssistanceCitation{
			RequirementId: graphql.ID(cite.RequirementID), Version: int32(cite.Version),
			Start: int32(cite.Start), End: int32(cite.End), Quote: cite.Quote,
		})
	}
	return out
}
