package analysis

import (
	"context"
	"errors"
	"time"

	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/infermeta"
	"github.com/VolkovDani/project-creator/internal/processgraph"
)

const processGraphPreflightTimeout = 2 * time.Minute

func (s *SummaryOllama) PlanProcessGraphWithContext(ctx context.Context, req processgraph.Request) (processgraph.BatchPlan, error) {
	limits, err := s.runtime.read(ctx)
	if err != nil {
		return processgraph.BatchPlan{}, err
	}
	return s.planProcessGraphConservatively(req, limits.PromptTokens)
}

func (s *SummaryOpenAICompatible) PlanProcessGraphWithContext(ctx context.Context, req processgraph.Request) (processgraph.BatchPlan, error) {
	ctx = infermeta.With(ctx, infermeta.ProcessGraph)
	limits, err := s.read(ctx)
	if err != nil {
		return processgraph.BatchPlan{}, err
	}
	if s.budget == nil {
		return s.planProcessGraphConservatively(req, limits.PromptTokens)
	}
	output, err := s.processGraphOutput(req.Mode)
	if err != nil {
		return processgraph.BatchPlan{}, err
	}
	matchGlossary := processGraphGlossaryMatches(req)
	measure, cancel := context.WithTimeout(ctx, processGraphPreflightTimeout)
	defer cancel()
	plan, err := planProcessGraph(req, func(batch processgraph.Request) (bool, error) {
		prompt := s.processGraphPrompt(batch, output.edgeLimit)
		input, err := renderProcessGraph(batch, matchGlossary, prompt, 0, false, nil)
		if err != nil {
			return false, err
		}
		return s.graphPromptFits(measure, input.messages, output.schema, limits)
	})
	if ctx.Err() != nil {
		return processgraph.BatchPlan{}, ctx.Err()
	}
	if err != nil {
		if s.compatibleChatLimits.managedNPU && limits != (chatlimit.Limits{}) {
			return processgraph.BatchPlan{}, err
		}
		// Older managers and profiles without a tokenizer keep the existing
		// conservative plan. Use one sizing method for the whole run.
		return s.planProcessGraphConservatively(req, limits.PromptTokens)
	}
	return plan, nil
}

func (s *SummaryOpenAICompatible) graphPromptFits(ctx context.Context, messages []map[string]string, schema map[string]any, limits chatlimit.Limits) (bool, error) {
	body := compatibleChatBody(s.budget, messages, summaryChatSchemaName, schema)
	if limits != (chatlimit.Limits{}) && (s.compatibleChatLimits.managedNPU || s.compatibleChatLimits.managedOllama) {
		err := s.prepare(ctx, s.budget, &body, limits, true)
		if errors.Is(err, errChatPromptLimit) {
			return false, nil
		}
		return err == nil, err
	}
	if err := checkEstimatedPrompt(messages, schema, limits.PromptTokens); err != nil {
		if errors.Is(err, errChatPromptLimit) {
			return false, nil
		}
		return false, err
	}
	budget, err := readCompatibleChatBudget(ctx, s.budget, body)
	if chatBudgetTooLarge(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return budget.InputTokens <= budget.MaxInputTokens, nil
}

func (s *SummaryOpenAICompatible) GenerateProcessGraphBatch(ctx context.Context, req processgraph.Request) (processgraph.Suggestion, error) {
	// Both the preflight and conservative plans already bounded these batches.
	return s.generateProcessGraphBatch(ctx, req, s.budget != nil)
}
