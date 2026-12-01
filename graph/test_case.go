package graph

import (
	"context"
	"errors"

	"github.com/VolkovDani/project-creator/internal/testcase"
	graphql "github.com/graph-gophers/graphql-go"
)

type TestCaseSourcePurpose string

func (TestCaseSourcePurpose) ImplementsGraphQLType(name string) bool {
	return name == "TestCaseSourcePurpose"
}

func (p *TestCaseSourcePurpose) UnmarshalGraphQL(input any) error {
	switch value := input.(type) {
	case string:
		if testcase.Purpose(value) == testcase.CoverageSource || testcase.Purpose(value) == testcase.EvidenceSource {
			*p = TestCaseSourcePurpose(value)
			return nil
		}
	}
	return errors.New("invalid test case source purpose")
}

func caseScope(ctx context.Context, project graphql.ID) testcase.Scope {
	return testcase.Scope{Workspace: workspace(ctx), Project: string(project)}
}

func testCasesTag(project string) string { return "project:" + project + ":test-cases" }

func addCaseSourceDependencies(ctx context.Context, project string) {
	addCacheDependency(ctx, testCasesTag(project))
	addCacheDependency(ctx, "project:"+project+":requirements")
	addCacheDependency(ctx, "project:"+project+":classifications")
}

func (r *Resolver) TestCases(ctx context.Context, args TestCasesArgs) (*TestCasePage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	scope := caseScope(ctx, args.ProjectId)
	cursorScope := scope.Workspace + "\x00" + scope.Project
	var requirement *string
	if args.RequirementId != nil {
		value := string(*args.RequirementId)
		cursorScope += "\x00" + value
		requirement = &value
	}
	const kind = "test-cases"
	page, after, err := casePageArgs(args.First, args.After, kind, cursorScope)
	if err != nil {
		return nil, err
	}
	out := &TestCasePage{Items: []*TestCaseItem{}, PageInfo: &PageInfo{}}
	authorized, err := testcase.ProjectExists(ctx, r.DB, scope)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if !authorized {
		return out, nil
	}
	addCacheDependency(ctx, testCasesTag(scope.Project))
	items, err := testcase.List(ctx, r.DB, scope, requirement, after, page+1)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	out.PageInfo.HasNextPage = len(items) > page
	for _, item := range items[:min(page, len(items))] {
		out.Items = append(out.Items, &TestCaseItem{ID: graphql.ID(item.ID), Title: item.Title, Revision: item.Revision})
		cursor := encodeConnectionCursor(kind, cursorScope, item.ID, item.ID)
		out.PageInfo.EndCursor = &cursor
	}
	return out, nil
}

func (r *Resolver) TestCase(ctx context.Context, args TestCaseArgs) (*TestCase, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	scope := caseScope(ctx, args.ProjectId)
	authorized, err := testcase.ProjectExists(ctx, r.DB, scope)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if !authorized {
		return nil, nil
	}
	addCacheDependency(ctx, testCasesTag(scope.Project))
	item, err := testcase.Get(ctx, r.DB, scope, string(args.ID))
	if err != nil {
		return nil, errors.New("storage failure")
	}
	return graphCase(args.ProjectId, item), nil
}

func (r *Resolver) TestCaseSource(ctx context.Context, args TestCaseSourceArgs) (*TestCaseSource, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	scope := caseScope(ctx, args.ProjectId)
	authorized, err := testcase.ProjectExists(ctx, r.DB, scope)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if !authorized {
		return nil, nil
	}
	addCaseSourceDependencies(ctx, scope.Project)
	source, err := testcase.GetSource(ctx, r.DB, scope, string(args.RequirementId), args.Version)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	return graphSource(source), nil
}

func (r *Resolver) TestCaseSources(ctx context.Context, args TestCaseSourcesArgs) (*TestCaseSourcePage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	scope := caseScope(ctx, args.ProjectId)
	cursorScope := scope.Workspace + "\x00" + scope.Project + "\x00" + string(args.Purpose)
	const kind = "test-case-sources"
	page, after, err := casePageArgs(args.First, args.After, kind, cursorScope)
	if err != nil {
		return nil, err
	}
	result := &TestCaseSourcePage{Items: []*TestCaseSourceItem{}, PageInfo: &PageInfo{}}
	authorized, err := testcase.ProjectExists(ctx, r.DB, scope)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if !authorized {
		return result, nil
	}
	addCaseSourceDependencies(ctx, scope.Project)
	items, err := testcase.ListSources(ctx, r.DB, scope, testcase.Purpose(args.Purpose), after, page+1)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	result.PageInfo.HasNextPage = len(items) > page
	for _, item := range items[:min(page, len(items))] {
		result.Items = append(result.Items, &TestCaseSourceItem{
			RequirementId: graphql.ID(item.RequirementID), Revision: graphSourceRevision(&item.Revision),
		})
		cursor := encodeConnectionCursor(kind, cursorScope, item.RequirementID, item.RequirementID)
		result.PageInfo.EndCursor = &cursor
	}
	return result, nil
}

func casePageArgs(first *int32, after *string, kind, scope string) (int, string, error) {
	size, err := connectionSize(first)
	if err != nil || after == nil {
		return size, "", err
	}
	cursor, err := decodeConnectionCursor(*after, kind, scope)
	return size, cursor.ID, err
}

func (r *Resolver) SaveTestCase(ctx context.Context, args SaveTestCaseArgs) (*TestCasePayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := args.Input
	if (in.ID == nil) != (in.Revision == nil) || in.ID != nil && (*in.ID == "" || *in.Revision < 1) {
		return &TestCasePayload{FieldErrors: []*FieldError{{
			Path: []string{"input", "revision"}, Code: "CONFLICT", MessageKey: "testCases.conflict", Params: []*ErrorParam{},
		}}}, nil
	}
	item := testcase.Case{Title: in.Title, ProductRole: in.ProductRole, InitialState: in.InitialState, Preconditions: in.Preconditions}
	if in.ID != nil {
		item.ID, item.Revision = string(*in.ID), *in.Revision
	}
	for _, step := range in.Steps {
		row := testcase.Step{ID: string(step.ID), Action: step.Action, ExpectedOutcome: step.ExpectedOutcome}
		for _, ref := range step.Evidence {
			row.Evidence = append(row.Evidence, testcase.Evidence{
				RequirementID: string(ref.RequirementId), Version: ref.Version, Start: ref.Start, End: ref.End,
			})
		}
		item.Steps = append(item.Steps, row)
	}
	for _, criterion := range in.PassCriteria {
		item.PassCriteria = append(item.PassCriteria, testcase.Criterion{ID: string(criterion.ID), Text: criterion.Text})
	}
	for _, ref := range in.Coverage {
		item.Coverage = append(item.Coverage, caseCoverage(ref))
	}
	scope := caseScope(ctx, in.ProjectId)
	saved, errs, err := testcase.Save(ctx, r.DB, scope, item)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if saved != nil {
		addCacheDependency(ctx, testCasesTag(scope.Project))
	}
	return &TestCasePayload{TestCase: graphCase(in.ProjectId, saved), FieldErrors: fieldErrors(errs)}, nil
}

func (r *Resolver) AttachTestCase(ctx context.Context, args AttachTestCaseArgs) (*TestCasePayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := args.Input
	scope := caseScope(ctx, in.ProjectId)
	saved, errs, err := testcase.Attach(ctx, r.DB, scope, string(in.ID), in.Revision, caseCoverage(in.Coverage))
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if saved != nil {
		addCacheDependency(ctx, testCasesTag(scope.Project))
	}
	return &TestCasePayload{TestCase: graphCase(in.ProjectId, saved), FieldErrors: fieldErrors(errs)}, nil
}

func (r *Resolver) SetEffectiveRequirementRevision(ctx context.Context, args SetEffectiveRequirementRevisionArgs) (*EffectiveRequirementRevisionPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := args.Input
	scope := caseScope(ctx, in.ProjectId)
	source, errs, err := testcase.SetEffective(ctx, r.DB, scope, testcase.Activation{
		RequirementID: string(in.RequirementId), Version: in.Version, ClassificationRevision: in.ClassificationRevision,
		ExpectedClassificationRevision: in.ExpectedClassificationRevision, ExpectedActivationRevision: in.ExpectedActivationRevision,
	})
	if err != nil {
		return nil, errors.New("storage failure")
	}
	if source != nil {
		addCacheDependency(ctx, testCasesTag(scope.Project))
	}
	return &EffectiveRequirementRevisionPayload{Source: graphSource(source), FieldErrors: fieldErrors(errs)}, nil
}

func caseCoverage(ref TestCaseCoverageInput) testcase.Coverage {
	return testcase.Coverage{RequirementID: string(ref.RequirementId), Version: ref.Version, Start: ref.Start, End: ref.End}
}

func graphCase(project graphql.ID, item *testcase.Case) *TestCase {
	if item == nil {
		return nil
	}
	out := &TestCase{
		ID: graphql.ID(item.ID), ProjectId: project, Revision: item.Revision,
		Title: item.Title, ProductRole: item.ProductRole, InitialState: item.InitialState, Preconditions: item.Preconditions,
		Steps: []*TestCaseStep{}, PassCriteria: []*TestCaseCriterion{}, Coverage: []*TestCaseCoverage{},
	}
	for _, step := range item.Steps {
		row := &TestCaseStep{ID: graphql.ID(step.ID), Action: step.Action, ExpectedOutcome: step.ExpectedOutcome, Evidence: []*TestCaseEvidence{}}
		for _, ref := range step.Evidence {
			row.Evidence = append(row.Evidence, &TestCaseEvidence{
				RequirementId: graphql.ID(ref.RequirementID), Version: ref.Version, Start: ref.Start, End: ref.End,
			})
		}
		out.Steps = append(out.Steps, row)
	}
	for _, criterion := range item.PassCriteria {
		out.PassCriteria = append(out.PassCriteria, &TestCaseCriterion{ID: graphql.ID(criterion.ID), Text: criterion.Text})
	}
	for _, ref := range item.Coverage {
		out.Coverage = append(out.Coverage, &TestCaseCoverage{
			RequirementId: graphql.ID(ref.RequirementID), Version: ref.Version, Start: ref.Start, End: ref.End,
		})
	}
	return out
}

func graphSource(source *testcase.Source) *TestCaseSource {
	if source == nil {
		return nil
	}
	return &TestCaseSource{
		RequirementId: graphql.ID(source.RequirementID), CurrentVersion: source.CurrentVersion, Archived: source.Archived, ActivationRevision: source.ActivationRevision,
		Effective: graphSourceRevision(source.Effective), Revision: graphSourceRevision(source.Revision),
	}
}

func graphSourceRevision(revision *testcase.Revision) *TestCaseSourceRevision {
	if revision == nil {
		return nil
	}
	return &TestCaseSourceRevision{
		Version: revision.Version, Text: revision.Text, ClassificationRevision: revision.ClassificationRevision,
		SemanticType: revision.SemanticType, RepresentationType: revision.RepresentationType,
	}
}
