package graph

import (
	"context"
	"errors"

	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	graphql "github.com/graph-gophers/graphql-go"
)

func (r *Resolver) ChatModelLimits(ctx context.Context, args ChatModelLimitsArgs) (*ChatModelLimits, error) {
	project, err := r.Project(ctx, ProjectArgs{ID: args.ProjectId})
	if err != nil || project == nil {
		return nil, chatlimit.ErrUnavailable
	}
	principal, _ := projectaccess.FromContext(ctx)
	out := &ChatModelLimits{Models: []*ChatModelLimit{}, CanEdit: !principal.Restricted() && r.ChatLimits.CanEdit(workspace(ctx))}
	if !out.CanEdit {
		return out, nil
	}
	addCacheDependency(ctx, "chat-model-limits")
	for _, model := range r.ChatLimits.Models() {
		limits, err := r.ChatLimits.Lookup(ctx, model.ID)
		if err != nil {
			return nil, chatlimit.ErrUnavailable
		}
		out.Models = append(out.Models, chatModelLimit(model, limits, model.Budget(ctx)))
	}
	return out, nil
}

func (r *Resolver) SetChatModelLimit(ctx context.Context, args SetChatModelLimitArgs) (*ChatModelLimitPayload, error) {
	project, err := r.Project(ctx, ProjectArgs{ID: args.ProjectId})
	if err != nil || project == nil || !r.ChatLimits.CanEdit(workspace(ctx)) {
		return nil, chatlimit.ErrUnavailable
	}
	payload := &ChatModelLimitPayload{FieldErrors: []*FieldError{}}
	settings, err := r.ChatLimits.Set(ctx, workspace(ctx), string(args.ModelId), chatlimit.Input{
		PromptTokens: args.Input.PromptTokens, ResponseTokens: args.Input.ResponseTokens,
		ThinkingTokenBudget:      args.Input.ThinkingTokenBudget.Value,
		ClearThinkingTokenBudget: args.Input.ThinkingTokenBudget.Set && args.Input.ThinkingTokenBudget.Value == nil,
	})
	if errors.Is(err, chatlimit.ErrUnavailable) {
		return nil, err
	}
	if err != nil {
		return nil, errors.New("cannot save chat model limits")
	}
	for _, invalid := range settings.FieldErrors {
		if invalid.Unsupported {
			payload.FieldErrors = append(payload.FieldErrors, &FieldError{
				Path: []string{"input", invalid.Field}, Code: "UNSUPPORTED", MessageKey: "chatLimits.thinkingUnsupported", Params: []*ErrorParam{},
			})
			continue
		}
		payload.FieldErrors = append(payload.FieldErrors, &FieldError{
			Path: []string{"input", invalid.Field}, Code: "INVALID_RANGE", MessageKey: "chatLimits.invalidTokens",
			Params: []*ErrorParam{{Key: "min", Value: int32(invalid.Min)}, {Key: "max", Value: int32(invalid.Max)}},
		})
	}
	if len(payload.FieldErrors) == 0 {
		payload.Model = chatModelLimit(settings.Model, settings.Limits, settings.Budget)
	}
	return payload, nil
}

func chatModelLimit(model chatlimit.Model, limits chatlimit.Limits, budget chatlimit.Budget) *ChatModelLimit {
	return &ChatModelLimit{
		ID: graphql.ID(model.ID), Name: model.Name, Counting: model.Counting, Roles: model.Roles,
		MaxPromptTokens:            tokenOverride(budget.MaxPromptTokens),
		MaxResponseTokens:          tokenOverride(budget.MaxResponseTokens),
		ContextTokens:              tokenOverride(budget.ContextTokens),
		SupportsThinkingBudget:     budget.SupportsThinkingBudget,
		MaxThinkingTokenBudget:     tokenOverride(budget.MaxThinkingTokenBudget),
		DefaultThinkingTokenBudget: optionalTokens(budget.DefaultThinkingTokenBudget),
		ThinkingTokenBudget:        optionalTokens(limits.ThinkingTokenBudget),
		PromptTokens:               tokenOverride(limits.PromptTokens),
		ResponseTokens:             tokenOverride(limits.ResponseTokens),
	}
}

func tokenOverride(value int) *int32 {
	if value == 0 {
		return nil
	}
	result := int32(value)
	return &result
}

func optionalTokens(value *int) *int32 {
	if value == nil {
		return nil
	}
	result := int32(*value)
	return &result
}
