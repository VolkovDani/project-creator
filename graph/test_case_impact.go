package graph

import (
	"context"
	"errors"

	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
	graphql "github.com/graph-gophers/graphql-go"
)

type TestCaseImpactDecision testcaseimpact.Decision

func (TestCaseImpactDecision) ImplementsGraphQLType(name string) bool {
	return name == "TestCaseImpactDecision"
}
func (d *TestCaseImpactDecision) UnmarshalGraphQL(raw any) error {
	switch raw {
	case "APPROVE":
		*d = TestCaseImpactDecision(testcaseimpact.Approve)
	case "REJECT":
		*d = TestCaseImpactDecision(testcaseimpact.Reject)
	default:
		return errors.New("invalid test case impact decision")
	}
	return nil
}

func (r *Resolver) TestCaseImpact(ctx context.Context, args TestCaseImpactArgs) (*TestCaseImpactReport, error) {
	scope, err := r.impactScope(ctx, args.ProjectId)
	if err != nil {
		return nil, err
	}
	addCacheDependency(ctx, "project:"+scope.ProjectID+":test-case-impact")
	report, err := r.ImpactReports.GetReport(ctx, scope, string(args.ID))
	if report == nil || err != nil {
		return nil, err
	}
	return impactReport(*report), nil
}

func (r *Resolver) StartTestCaseImpact(ctx context.Context, args StartTestCaseImpactArgs) (*TestCaseImpactPayload, error) {
	scope, err := r.impactScope(ctx, args.ProjectId)
	if err != nil {
		return nil, err
	}
	report, err := r.ImpactScanner.Run(ctx, scope, string(args.RequirementId), args.Locale)
	switch {
	case errors.Is(err, testcaseimpact.ErrStale), errors.Is(err, testcaseimpact.ErrStaleReport):
		return &TestCaseImpactPayload{Status: "stale"}, nil
	case errors.Is(err, testcaseimpact.ErrUnavailable):
		return &TestCaseImpactPayload{Status: "unavailable"}, nil
	case err != nil:
		return &TestCaseImpactPayload{Status: "failed"}, nil
	default:
		return &TestCaseImpactPayload{Status: "ready", Report: impactReport(*report)}, nil
	}
}

func (r *Resolver) DecideTestCaseImpactEdit(ctx context.Context, args DecideTestCaseImpactEditArgs) (*TestCaseImpactDecisionPayload, error) {
	scope, err := r.impactScope(ctx, args.ProjectId)
	if err != nil {
		return nil, err
	}
	outcome, err := r.ImpactReports.Decide(ctx, scope, string(args.ReportId), string(args.EditId), testcaseimpact.Decision(args.Decision))
	if err != nil {
		return nil, errors.New("cannot save test case impact decision")
	}
	return &TestCaseImpactDecisionPayload{Status: string(outcome)}, nil
}

func (r *Resolver) impactScope(ctx context.Context, projectID graphql.ID) (testcaseimpact.Scope, error) {
	project, err := r.Project(ctx, ProjectArgs{ID: projectID})
	if err != nil || project == nil || r.ImpactReports == nil {
		return testcaseimpact.Scope{}, testcaseimpact.ErrUnavailable
	}
	return testcaseimpact.Scope{Workspace: workspace(ctx), ProjectID: string(projectID)}, nil
}

func impactReport(report testcaseimpact.Report) *TestCaseImpactReport {
	out := &TestCaseImpactReport{
		ID: graphql.ID(report.ID), RequirementId: graphql.ID(report.RequirementID),
		PreviousVersion: int32(report.PreviousVersion), EffectiveVersion: int32(report.EffectiveVersion),
		Incomplete: report.Incomplete, Examined: impactCases(report.Examined), Candidates: impactCases(report.Candidates),
		Edits: make([]*TestCaseImpactEdit, 0, len(report.Edits)),
	}
	for _, edit := range report.Edits {
		citations := make([]*TestCaseImpactCitation, 0, len(edit.Citations))
		for _, c := range edit.Citations {
			citations = append(citations, &TestCaseImpactCitation{
				RequirementId: graphql.ID(c.RequirementID), Version: int32(c.Version),
				Start: int32(c.Start), End: int32(c.End), Quote: c.Quote,
			})
		}
		out.Edits = append(out.Edits, &TestCaseImpactEdit{
			ID: graphql.ID(edit.ID), CaseId: graphql.ID(edit.CaseID), CaseTitle: edit.CaseTitle, FieldId: edit.FieldID,
			Before: edit.Before, After: edit.After, Role: edit.Role, State: edit.State, Preconditions: edit.Preconditions,
			Reason: edit.Reason, Decision: string(edit.Decision), Citations: citations,
		})
	}
	return out
}

func impactCases(items []testcaseimpact.CaseSummary) []*TestCaseImpactCase {
	cases := make([]*TestCaseImpactCase, 0, len(items))
	for _, item := range items {
		cases = append(cases, &TestCaseImpactCase{ID: graphql.ID(item.ID), Title: item.Title})
	}
	return cases
}
