package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/oaicompat"
)

var errChatPromptLimit = errors.New("complete chat prompt exceeds its token limit")
var errChatBudgetUnavailable = errors.New("chat provider token budget unavailable")

type chatModelLimits struct {
	model  chatlimit.Model
	limits func(context.Context, string) (chatlimit.Limits, error)
}

func newChatModelLimits(name, counting, identity string) chatModelLimits {
	hash := sha256.Sum256([]byte(identity))
	return chatModelLimits{model: chatlimit.Model{ID: hex.EncodeToString(hash[:]), Name: name, Counting: counting}}
}

func (m chatModelLimits) ChatModel() chatlimit.Model { return m.model }

// SetChatLimits installs the lookup during adapter setup, before serving requests.
func (m *chatModelLimits) SetChatLimits(lookup func(context.Context, string) (chatlimit.Limits, error)) {
	m.limits = lookup
}

func (m chatModelLimits) read(ctx context.Context) (chatlimit.Limits, error) {
	if m.limits == nil {
		return chatlimit.Limits{}, nil
	}
	return m.limits(ctx, m.model.ID)
}

func capTokens(ceiling, override int) int {
	if override <= 0 {
		return ceiling
	}
	if ceiling <= 0 {
		return override
	}
	return min(ceiling, override)
}

func checkEstimatedPrompt(messages []map[string]string, schema map[string]any, ceiling int) error {
	if ceiling <= 0 {
		return nil
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		return errors.New("invalid chat response schema")
	}
	// Count every UTF-8 byte in the messages and schema, plus allowances for
	// the provider's chat template and message delimiters. This is an estimate.
	const templateAllowance, messageAllowance = 256, 32
	estimate := templateAllowance + len(raw)
	for _, message := range messages {
		estimate += len(message["role"]) + len(message["content"]) + messageAllowance
	}
	if estimate > ceiling {
		return errChatPromptLimit
	}
	return nil
}

type compatibleChatLimits struct {
	chatModelLimits
	managedNPU, managedOllama, managedVLLM bool
}

func newCompatibleChatLimits(client *oaicompat.Client, localManagedChat bool) *compatibleChatLimits {
	model := client.Model()
	npu := localManagedChat && managedNPUModelID.MatchString(model)
	counting := "estimated"
	if npu {
		counting = "exact"
	}
	limits := &compatibleChatLimits{
		chatModelLimits: newChatModelLimits(model, counting, "compatible\n"+client.Identity()),
		managedNPU:      npu,
		managedOllama:   localManagedChat && strings.HasPrefix(model, "ollama."),
		managedVLLM:     strings.HasPrefix(model, "vllm.") && managedChatModelID.MatchString(model),
	}
	if limits.managedOllama || limits.managedNPU {
		limits.model.ReadBudget = func(ctx context.Context) chatlimit.Budget {
			return managedProfileBudget(ctx, client, limits.managedOllama)
		}
	} else if limits.managedVLLM {
		limits.model.ReadBudget = func(ctx context.Context) chatlimit.Budget {
			return managedVLLMBudget(ctx, client)
		}
	}
	return limits
}

// The profile supplies its own completion reserve when the request omits a cap.
// Token counting needs a valid chat request but no project or user content.
func managedProfileBudget(ctx context.Context, client *oaicompat.Client, ollama bool) chatlimit.Budget {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request := compatibleChatBody(client, []map[string]string{{"role": "user", "content": "."}}, "token_limits", map[string]any{"type": "object"})
	request.MaxCompletionTokens = 0
	budget, err := readCompatibleChatBudget(ctx, client, request)
	if err != nil || (!ollama && !*budget.Exact) || budget.MaxInputTokens > math.MaxInt32 || budget.MaxCompletionTokens > math.MaxInt32 {
		return chatlimit.Budget{}
	}
	out := chatlimit.Budget{MaxPromptTokens: budget.MaxInputTokens, MaxResponseTokens: budget.MaxCompletionTokens}
	if ollama {
		if budget.MaxInputTokens > math.MaxInt32-budget.MaxCompletionTokens {
			return chatlimit.Budget{}
		}
		out.ContextTokens = budget.MaxInputTokens + budget.MaxCompletionTokens
		out.MaxPromptTokens = out.ContextTokens - 1
	}
	return out
}

func chatBudgetUnsupported(err error) bool {
	var status oaicompat.HTTPStatusError
	return errors.As(err, &status) && (status == http.StatusNotFound ||
		status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented)
}

func chatBudgetTooLarge(err error) bool {
	var status oaicompat.HTTPStatusError
	return errors.Is(err, errChatPromptLimit) || errors.As(err, &status) && status == http.StatusRequestEntityTooLarge
}

func (l *compatibleChatLimits) complete(ctx context.Context, client *oaicompat.Client, messages []map[string]string, name string, schema map[string]any) (string, error) {
	body := compatibleChatBody(client, messages, name, schema)
	return l.completeRequest(ctx, client, body)
}

func (l *compatibleChatLimits) completeRequest(ctx context.Context, client *oaicompat.Client, body compatibleChatRequest) (string, error) {
	limits, err := l.read(ctx)
	if err != nil {
		return "", err
	}
	if limits != (chatlimit.Limits{}) {
		if err := l.prepare(ctx, client, &body, limits, false); err != nil {
			return "", err
		}
	}
	return completeCompatibleChat(ctx, client, body)
}

func managedVLLMBudget(ctx context.Context, client *oaicompat.Client) chatlimit.Budget {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var inventory struct {
		Data []struct {
			ID                  string `json:"id"`
			Provider            string `json:"provider"`
			Role                string `json:"role"`
			MaxCompletionTokens int    `json:"max_completion_tokens"`
			Reasoning           *struct {
				Max     int  `json:"max_thinking_token_budget"`
				Default *int `json:"default_thinking_token_budget"`
			} `json:"reasoning"`
		} `json:"data"`
	}
	if err := client.Get(ctx, "/models", &inventory); err != nil {
		return chatlimit.Budget{}
	}
	for _, profile := range inventory.Data {
		if profile.ID != client.Model() || profile.Provider != "vllm" || profile.Role != "chat" {
			continue
		}
		// The settings API represents token counts with GraphQL Int.
		budget := chatlimit.Budget{MaxResponseTokens: min(profile.MaxCompletionTokens, math.MaxInt32)}
		if policy := profile.Reasoning; policy != nil {
			budget.SupportsThinkingBudget = true
			budget.MaxThinkingTokenBudget = min(policy.Max, math.MaxInt32)
			if policy.Default != nil || budget.MaxThinkingTokenBudget > 0 {
				fallback := budget.MaxThinkingTokenBudget
				if policy.Default != nil {
					fallback = min(*policy.Default, math.MaxInt32)
				}
				if budget.MaxResponseTokens > 0 {
					fallback = min(fallback, budget.MaxResponseTokens-1)
				}
				budget.DefaultThinkingTokenBudget = &fallback
			}
		}
		return budget
	}
	return chatlimit.Budget{}
}

// The manager retains its original request limit for managed Ollama and NPU.
const legacyManagerMaxResponseTokens = 16384

func (l *compatibleChatLimits) prepare(ctx context.Context, client *oaicompat.Client, body *compatibleChatRequest, limits chatlimit.Limits, requireProviderBudget bool) error {
	defaultResponse := body.MaxCompletionTokens
	response := capTokens(defaultResponse, limits.ResponseTokens)
	if l.managedVLLM && (limits.ResponseTokens > 0 || limits.ThinkingTokenBudget != nil) {
		budget := managedVLLMBudget(ctx, client)
		if err := ctx.Err(); err != nil {
			return err
		}
		if budget.MaxResponseTokens > 0 && limits.ResponseTokens > 0 {
			response = min(budget.MaxResponseTokens, limits.ResponseTokens)
		}
		if saved := limits.ThinkingTokenBudget; saved != nil {
			if !budget.SupportsThinkingBudget || (*saved > 0 && budget.MaxThinkingTokenBudget == 0) {
				return errChatBudgetUnavailable
			}
			thinking := min(*saved, budget.MaxThinkingTokenBudget)
			// Profiles and the per-operation completion limit can change after the setting is saved.
			if total := capTokens(budget.MaxResponseTokens, response); total > 0 {
				thinking = min(thinking, total-1)
			}
			body.ThinkingTokenBudget = &thinking
		}
	}
	if l.managedNPU || l.managedOllama {
		response = min(response, legacyManagerMaxResponseTokens)
	}
	prompt := limits.PromptTokens
	if l.managedOllama {
		// The manager's Ollama adapter treats max_completion_tokens as an
		// override. Read its profile without it before choosing the lower limit.
		profileRequest := *body
		profileRequest.MaxCompletionTokens = 0
		budget, err := readCompatibleChatBudget(ctx, client, profileRequest)
		switch {
		case err == nil:
			response = capTokens(budget.MaxCompletionTokens, response)
			if defaultResponse != 0 || limits.ResponseTokens != 0 {
				body.MaxCompletionTokens = response
			}
			if budget.InputTokens-budget.MaxInputTokens > budget.MaxCompletionTokens-response ||
				(prompt > 0 && budget.InputTokens > prompt) {
				return errChatPromptLimit
			}
			return nil
		case chatBudgetTooLarge(err):
			return errChatPromptLimit
		case !chatBudgetUnsupported(err):
			return err
		case requireProviderBudget:
			return errChatBudgetUnavailable
		case defaultResponse == 0 && limits.ResponseTokens > 0:
			// A guessed override could raise an assessment profile's existing cap.
			return errChatBudgetUnavailable
		}
	}
	body.MaxCompletionTokens = response
	if !l.managedNPU {
		return checkEstimatedPrompt(body.Messages, body.ResponseFormat.JSONSchema.Schema, prompt)
	}
	budget, err := readCompatibleChatBudget(ctx, client, *body)
	if chatBudgetTooLarge(err) {
		return errChatPromptLimit
	}
	if err != nil {
		return err
	}
	if !*budget.Exact {
		return errChatBudgetUnavailable
	}
	if budget.InputTokens > capTokens(budget.MaxInputTokens, prompt) {
		return errChatPromptLimit
	}
	return nil
}
