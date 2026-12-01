package graph

import (
	"context"
	"errors"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/chatlimit"
	graphql "github.com/graph-gophers/graphql-go"
)

func (r *Resolver) ChatModelLimits(ctx context.Context, args ChatModelLimitsArgs) (*ChatModelLimits, error) {
	project, err := r.Project(ctx, ProjectArgs{ID: args.ProjectId})
	if err != nil || project == nil {
		return nil, chatlimit.ErrUnavailable
	}
	out := &ChatModelLimits{Models: []*ChatModelLimit{}, CanEdit: r.ChatLimits.CanEdit(workspace(ctx))}
	if !out.CanEdit {
		return out, nil
	}
	addCacheDependency(ctx, "chat-model-limits")
	for _, model := range r.ChatLimits.Models() {
		limits, err := r.ChatLimits.Lookup(ctx, model.ID)
		if err != nil {
			return nil, chatlimit.ErrUnavailable
		}
		out.Models = append(out.Models, chatModelLimit(model, limits))
	}
	return out, nil
}

func (r *Resolver) SetChatModelLimit(ctx context.Context, args SetChatModelLimitArgs) (*ChatModelLimitPayload, error) {
	project, err := r.Project(ctx, ProjectArgs{ID: args.ProjectId})
	if err != nil || project == nil || !r.ChatLimits.CanEdit(workspace(ctx)) {
		return nil, chatlimit.ErrUnavailable
	}
	payload := &ChatModelLimitPayload{FieldErrors: []*FieldError{}}
	var limits chatlimit.Limits
	for _, field := range []struct {
		name   string
		value  *int32
		target *int
	}{
		{"promptTokens", args.Input.PromptTokens, &limits.PromptTokens},
		{"responseTokens", args.Input.ResponseTokens, &limits.ResponseTokens},
	} {
		if field.value == nil {
			continue
		}
		if !chatlimit.ValidOverride(int(*field.value)) {
			rules := contracts.ChatModelLimitRules()
			payload.FieldErrors = append(payload.FieldErrors, &FieldError{
				Path: []string{"input", field.name}, Code: "INVALID_RANGE", MessageKey: "chatLimits.invalidTokens",
				Params: []*ErrorParam{{Key: "min", Value: int32(rules.MinTokens)}, {Key: "max", Value: int32(rules.MaxTokens)}},
			})
			continue
		}
		*field.target = int(*field.value)
	}
	if len(payload.FieldErrors) > 0 {
		return payload, nil
	}
	for _, model := range r.ChatLimits.Models() {
		if model.ID != string(args.ModelId) {
			continue
		}
		if err := r.ChatLimits.Set(ctx, workspace(ctx), model.ID, limits); err != nil {
			return nil, errors.New("cannot save chat model limits")
		}
		payload.Model = chatModelLimit(model, limits)
		return payload, nil
	}
	return nil, chatlimit.ErrUnavailable
}

func chatModelLimit(model chatlimit.Model, limits chatlimit.Limits) *ChatModelLimit {
	return &ChatModelLimit{
		ID: graphql.ID(model.ID), Name: model.Name, Counting: model.Counting, Roles: model.Roles,
		PromptTokens: tokenOverride(limits.PromptTokens), ResponseTokens: tokenOverride(limits.ResponseTokens),
	}
}

func tokenOverride(value int) *int32 {
	if value == 0 {
		return nil
	}
	result := int32(value)
	return &result
}
