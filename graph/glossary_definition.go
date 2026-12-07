package graph

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/VolkovDani/project-creator/internal/glossary"
)

func (r *Resolver) SuggestGlossaryDefinition(ctx context.Context, a SuggestGlossaryDefinitionArgs) (*GlossaryDefinitionSuggestion, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	in := a.Input
	name, errs := glossary.DraftName(in.Name)
	if len(errs) > 0 {
		return &GlossaryDefinitionSuggestion{Status: "invalid", FieldErrors: fieldErrors(errs)}, nil
	}

	const sourceQuery = "FROM active_requirements WHERE workspace=$1 AND project_id=$2 AND id=$3 AND version=$4"
	scope := glossary.DefinitionSource{
		Workspace: workspace(ctx), ProjectID: string(in.ProjectId), ID: string(in.SourceId), Version: int(in.SourceVersion),
	}
	args := []any{scope.Workspace, scope.ProjectID, scope.ID, scope.Version}
	var source string
	err := r.DB.QueryRowContext(ctx, "SELECT text "+sourceQuery, args...).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return &GlossaryDefinitionSuggestion{Status: "stale"}, nil
	}
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}

	candidates := glossary.Candidates(source)
	index := slices.IndexFunc(candidates, func(candidate glossary.Candidate) bool {
		return candidate.Start == int(in.Start) && candidate.End == int(in.End)
	})
	if index < 0 {
		return &GlossaryDefinitionSuggestion{Status: "stale"}, nil
	}
	candidate := candidates[index]
	if r.Definitions == nil || r.DefinitionCache == nil {
		return &GlossaryDefinitionSuggestion{Status: "unavailable"}, nil
	}
	profile := r.Definitions.DefinitionProfile()
	if profile == "" {
		return &GlossaryDefinitionSuggestion{Status: "unavailable"}, nil
	}
	if name == "" {
		name = candidate.Name
	}
	request := glossary.DefinitionRequest{
		Text: source, Name: name, Abbreviation: candidate.Abbreviation, Start: candidate.Start, End: candidate.End,
	}
	draft, reused, err := r.DefinitionCache.Get(ctx, scope, profile, request)
	if err != nil {
		return nil, errors.New("glossary unavailable")
	}
	var saveErr error
	if !reused {
		draft, err = r.Definitions.SuggestDefinition(ctx, request)
		if err != nil || (draft.Text != "" && !draft.Valid()) {
			return &GlossaryDefinitionSuggestion{Status: "unavailable"}, nil
		}
		if draft.Text != "" {
			saveErr = r.DefinitionCache.Save(ctx, scope, profile, request, draft)
		}
	}
	// An edit can happen during a cache lookup or inference. Only return a draft for the current source.
	var current bool
	if err := r.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT "+sourceQuery+" AND text=$5)", append(args, source)...).Scan(&current); err != nil {
		return nil, errors.New("glossary unavailable")
	}
	if !current {
		return &GlossaryDefinitionSuggestion{Status: "stale"}, nil
	}
	if saveErr != nil {
		return nil, errors.New("glossary unavailable")
	}
	if draft.Text == "" {
		return &GlossaryDefinitionSuggestion{Status: "insufficient"}, nil
	}
	status := "suggested"
	if draft.Hypothesis {
		status = "hypothesis"
	}
	return &GlossaryDefinitionSuggestion{Status: status, Definition: &draft.Text}, nil
}
