package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/classification"
	"github.com/VolkovDani/project-creator/internal/explanation"
	"github.com/VolkovDani/project-creator/internal/processgraph"
)

func TestOllamaChatLimitsApplyToNewCallsOnly(t *testing.T) {
	var seen []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			modelTags(w)
			return
		}
		var body struct {
			Options  map[string]int
			Messages []map[string]string
			Format   map[string]any
			Shift    *bool
			Truncate *bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "/api/chat" || body.Options["num_ctx"] != 32768 || len(body.Messages) != 2 || body.Format["type"] != "object" {
			t.Errorf("unexpected chat request: %+v", body)
			return
		}
		if !strings.Contains(body.Messages[1]["content"], pairFixture().Left.Text) {
			t.Error("chat input changed")
		}
		if body.Options["num_predict"] == 64 && (body.Truncate == nil || *body.Truncate || body.Shift == nil || *body.Shift) {
			t.Error("chat with limits did not explicitly disable truncation")
		}
		seen = append(seen, body.Options["num_predict"])
		chatEnvelope(w, findingJSON())
	}))
	defer server.Close()
	model, err := NewOllama(server.URL, "qwen2.5:7b", pinnedDigest)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := NewSummaryOllama(server.URL, "qwen2.5:7b", pinnedDigest)
	if err != nil {
		t.Fatal(err)
	}
	info := model.ChatModel()
	if info.ID == "" || info.ID != summary.ChatModel().ID || info.Counting != "estimated" || strings.Contains(info.ID, server.URL) {
		t.Fatalf("unexpected model identity: %+v", info)
	}
	profile := model.Profile()
	selected := chatlimit.Limits{PromptTokens: 1, ResponseTokens: 64}
	model.SetChatLimits(func(_ context.Context, id string) (chatlimit.Limits, error) {
		if id != info.ID {
			t.Errorf("lookup ID: %q", id)
		}
		return selected, nil
	})
	if _, err := model.Compare(t.Context(), pairFixture()); !errors.Is(err, errChatPromptLimit) || len(seen) != 0 {
		t.Fatalf("oversized prompt reached generation: %v, %v", err, seen)
	}
	selected.PromptTokens = 0
	if _, err := model.Compare(t.Context(), pairFixture()); err != nil {
		t.Fatal(err)
	}
	selected = chatlimit.Limits{ResponseTokens: 2048}
	if _, err := model.Compare(t.Context(), pairFixture()); err != nil {
		t.Fatal(err)
	}
	selected = chatlimit.Limits{}
	if _, err := model.Compare(t.Context(), pairFixture()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || seen[0] != 64 || seen[1] != 1024 || seen[2] != 1024 || profile != model.Profile() {
		t.Fatalf("completion limits or cache identity changed unexpectedly: %v", seen)
	}
}

func TestDirectCompatibleChatCountsSchemaWithoutCallingTokenizer(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected endpoint %q", r.URL.Path)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["max_completion_tokens"] != float64(32) {
			t.Errorf("unexpected completion request: %v, %v", body, err)
		}
		writeCompatibleTestCompletion(w, findingJSON())
	}))
	defer server.Close()
	model, _ := NewOpenAICompatible(server.URL+"/v1", "test-model", "fixture-key")
	if model.ChatModel().Counting != "estimated" {
		t.Fatalf("unexpected counting method: %+v", model.ChatModel())
	}
	cap := chatlimit.Limits{PromptTokens: 350, ResponseTokens: 32}
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) { return cap, nil })
	messages := []map[string]string{{"role": "user", "content": "short"}}
	schema := map[string]any{"type": "string", "description": strings.Repeat("x", 400)}
	if _, err := model.chat(t.Context(), messages, "fixture", schema); !errors.Is(err, errChatPromptLimit) || calls != 0 {
		t.Fatalf("oversized schema reached generation: %v, %d", err, calls)
	}
	delete(schema, "description")
	if _, err := model.chat(t.Context(), messages, "fixture", schema); err != nil || calls != 1 {
		t.Fatalf("allowed prompt: %v, %d", err, calls)
	}
}

func TestVLLMSummaryUsesConfiguredResponseLimitWithinManagerCeiling(t *testing.T) {
	const id = "vllm.nemotron-lightning." + pinnedDigest
	requests := make(chan int, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"id": "vllm.other." + pinnedDigest, "provider": "vllm", "role": "chat", "max_completion_tokens": 64},
				{"id": id, "provider": "vllm", "role": "chat", "max_completion_tokens": 32768},
			}})
		case "/v1/chat/completions":
			var body compatibleChatRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			if body.Model != id || body.ResponseFormat.JSONSchema.Name != summaryChatSchemaName {
				t.Errorf("unexpected summary request: %+v", body)
			}
			requests <- body.MaxCompletionTokens
			writeCompatibleTestCompletion(w, `{"summary":"Show saved reports to the user."}`)
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
		}
	}))
	defer server.Close()
	model, err := NewSummaryOpenAICompatible(server.URL+"/v1", id, "", "en")
	if err != nil {
		t.Fatal(err)
	}
	source := Source{ID: "report", Version: 1, Text: "Show saved reports to the user."}
	var selected chatlimit.Limits
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) { return selected, nil })
	if budget := model.ChatModel().Budget(t.Context()); budget.MaxResponseTokens != 32768 {
		t.Errorf("settings ceiling = %d, want 32768", budget.MaxResponseTokens)
	}
	for _, tt := range []struct{ selected, want int }{{0, 1024}, {512, 512}, {20000, 20000}, {40000, 32768}} {
		selected.ResponseTokens = tt.selected
		if _, err := model.Summarize(t.Context(), source); err != nil {
			t.Fatal(err)
		}
		if got := <-requests; got != tt.want {
			t.Errorf("response setting %d sent %d, want %d", tt.selected, got, tt.want)
		}
	}
	selected = chatlimit.Limits{PromptTokens: 1, ResponseTokens: 4096}
	if _, err := model.Summarize(t.Context(), source); !errors.Is(err, ErrSummaryInputTooLong) || len(requests) != 0 {
		t.Fatalf("oversized input reached the model with a higher response setting: %v", err)
	}
}

func TestVLLMReasoningOverrideRespectsCurrentProfileAndCompletionBudget(t *testing.T) {
	const id = "vllm.nemotron-lightning." + pinnedDigest
	profile := map[string]any{"id": id, "provider": "vllm", "role": "chat", "max_completion_tokens": 256}
	raw := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{profile}})
		case "/v1/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			raw <- body
			writeCompatibleTestCompletion(w, "{}")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	model, err := NewOpenAICompatible(server.URL+"/v1", id, "")
	if err != nil {
		t.Fatal(err)
	}
	selected := 512
	limits := chatlimit.Limits{ThinkingTokenBudget: &selected}
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) { return limits, nil })
	messages := []map[string]string{{"role": "user", "content": "Test"}}
	schema := map[string]any{"type": "object"}
	call := func() error { _, err := model.chat(t.Context(), messages, "fixture", schema); return err }
	// A saved override must not silently turn into unlimited reasoning if support disappears.
	if err := call(); !errors.Is(err, errChatBudgetUnavailable) || len(raw) > 0 {
		t.Fatalf("missing capability: %v", err)
	}
	profile["reasoning"] = map[string]int{"max_thinking_token_budget": 400}
	if budget := model.ChatModel().Budget(t.Context()); budget.DefaultThinkingTokenBudget == nil || *budget.DefaultThinkingTokenBudget != 255 {
		t.Fatalf("the manager inherits its reasoning ceiling when no separate default is configured: %+v", budget)
	}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if got := (<-raw)["thinking_token_budget"]; got != float64(255) {
		t.Fatalf("profile completion cap should leave a token for the answer: %v", got)
	}
	limits.ResponseTokens = 100
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if got := (<-raw)["thinking_token_budget"]; got != float64(99) {
		t.Fatalf("lower request cap: %v", got)
	}
	limits.ResponseTokens = 0
	profile["reasoning"] = map[string]int{"max_thinking_token_budget": 32}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if got := (<-raw)["thinking_token_budget"]; got != float64(32) {
		t.Fatalf("lower model reasoning cap: %v", got)
	}
	profile["reasoning"] = map[string]int{}
	if err := call(); !errors.Is(err, errChatBudgetUnavailable) || len(raw) > 0 {
		t.Fatalf("numeric budget on disable-only model: %v", err)
	}
	selected = 0
	if err := call(); err != nil {
		t.Fatal(err)
	}
	if got := (<-raw)["thinking_token_budget"]; got != float64(0) {
		t.Fatalf("explicit off on disable-only model: %v", got)
	}
}

func TestManagedNPUChatMustMeasureTheExactRequest(t *testing.T) {
	const id = "openvino-npu.sample." + pinnedDigest
	var measured []byte
	var completions int
	exact := true
	limit := 800
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/v1/chat/token-count":
			measured = append([]byte(nil), body...)
			_ = json.NewEncoder(w).Encode(map[string]any{"model": id, "input_tokens": 777, "max_input_tokens": limit, "max_completion_tokens": 24, "exact": exact})
		case "/v1/chat/completions":
			completions++
			if !bytes.Equal(measured, body) {
				t.Errorf("measured and generated requests differ")
			}
			writeCompatibleTestCompletion(w, "{}")
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
		}
	}))
	defer server.Close()
	model, _ := NewOpenAICompatible(server.URL+"/v1", id, "")
	summary, _ := NewSummaryOpenAICompatible(server.URL+"/v1", id, "", "en")
	if info := model.ChatModel(); info.Counting != "exact" || info.ID != summary.ChatModel().ID {
		t.Fatalf("unexpected model identity: %+v", info)
	}
	selected := chatlimit.Limits{PromptTokens: 776, ResponseTokens: 24}
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) { return selected, nil })
	messages := []map[string]string{{"role": "user", "content": "whole source"}}
	schema := map[string]any{"type": "object"}
	ctx := t.Context()
	if _, err := model.chat(ctx, messages, "fixture", schema); !errors.Is(err, errChatPromptLimit) || completions != 0 {
		t.Fatalf("operator ceiling not applied: %v, %d", err, completions)
	}
	selected.PromptTokens = 777
	limit = 776
	if _, err := model.chat(ctx, messages, "fixture", schema); !errors.Is(err, errChatPromptLimit) || completions != 0 {
		t.Fatalf("profile ceiling not applied: %v, %d", err, completions)
	}
	limit = 800
	exact = false
	if _, err := model.chat(ctx, messages, "fixture", schema); err == nil || completions != 0 {
		t.Fatalf("inexact NPU count fell through: %v, %d", err, completions)
	}
	exact = true
	if _, err := model.chat(ctx, messages, "fixture", schema); err != nil || completions != 1 {
		t.Fatalf("at-limit input should generate: %v, %d", err, completions)
	}
	if !strings.Contains(string(measured), `"max_completion_tokens":24`) || !strings.Contains(string(measured), `"content":"whole source"`) {
		t.Errorf("missing parts of counted request: %s", measured)
	}
}

func writeCompatibleTestCompletion(w http.ResponseWriter, content string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
		"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": content},
	}}})
}

func TestManagedOllamaChatKeepsLowerProfileCeiling(t *testing.T) {
	const id = "ollama.sample." + pinnedDigest
	var completed int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body tokenPlanChat
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/v1/chat/token-count":
			if body.MaxCompletionTokens != 0 {
				t.Error("profile count received an overriding completion cap")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": id, "input_tokens": 450,
				"max_input_tokens": 500, "max_completion_tokens": 80, "exact": false})
		case "/v1/chat/completions":
			completed++
			if body.MaxCompletionTokens != 80 {
				t.Errorf("completion cap = %d, want the profile ceiling of 80", body.MaxCompletionTokens)
			}
			writeCompatibleTestCompletion(w, "{}")
		default:
			t.Errorf("unexpected endpoint %q", r.URL.Path)
		}
	}))
	defer server.Close()
	model, _ := NewOpenAICompatible(server.URL+"/v1", id, "")
	limits := chatlimit.Limits{PromptTokens: 449, ResponseTokens: 120}
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) { return limits, nil })
	messages := []map[string]string{{"role": "user", "content": "whole source"}}
	schema := map[string]any{"type": "object"}
	if _, err := model.chat(t.Context(), messages, "fixture", schema); !errors.Is(err, errChatPromptLimit) || completed != 0 {
		t.Fatalf("profile estimate did not enforce prompt cap: completions=%d, err=%v", completed, err)
	}
	limits.PromptTokens = 450
	if _, err := model.chat(t.Context(), messages, "fixture", schema); err != nil || completed != 1 {
		t.Fatalf("at-limit input should generate: completions=%d, err=%v", completed, err)
	}
}

func TestManagedAssessmentDoesNotGenerateAnyAxisWhenOneExceedsTheOperatorCap(t *testing.T) {
	const id = "openvino-npu.sample." + pinnedDigest
	var measured int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/token-count" {
			t.Errorf("unexpected inference request %q", r.URL.Path)
			return
		}
		var body tokenPlanChat
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.MaxCompletionTokens != 100 || len(body.Messages) != 2 {
			t.Errorf("unexpected count request: %+v, %v", body, err)
			return
		}
		measured++
		_ = json.NewEncoder(w).Encode(map[string]any{"model": id, "input_tokens": 400 + measured,
			"max_input_tokens": 1000, "max_completion_tokens": 100, "exact": true})
	}))
	defer server.Close()
	model, _ := NewOpenAICompatible(server.URL+"/v1", id, "")
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) {
		return chatlimit.Limits{PromptTokens: 401, ResponseTokens: 100}, nil
	})
	_, err := model.ExplainClassification(t.Context(), explanation.Source{
		Text: "Export annual receipts.", Suggestion: &classification.Entry{Semantic: "functional_requirement", Representation: "statement"},
	}, explanation.Target{Semantic: "functional_requirement", Representation: "statement", Locale: "en"})
	if !errors.Is(err, explanation.ErrInputTooLong) || measured != 2 {
		t.Fatalf("got %d probes and %v", measured, err)
	}
}

func TestLegacyNPUForwardsOverridesAndRecognizesPromptRejection(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "npu.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		var netErr *net.OpError
		if !errors.As(err, &netErr) {
			t.Fatal(err)
		}
		t.Skipf("Unix socket test unavailable: %v", err)
	}
	var checked bool
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"profile": pinnedDigest, "device": "NPU"})
			return
		}
		var body struct {
			Prompt   int `json:"max_prompt_tokens"`
			Response int `json:"max_new_tokens"`
			Pair     Pair
			Schema   map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Prompt != 20 || body.Response != 50 ||
			body.Pair.Left.Text == "" || body.Pair.Right.Text == "" || body.Schema["type"] != "object" {
			t.Errorf("unexpected request: %+v, %v", body, err)
			return
		}
		checked = true
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "INPUT_TOKEN_LIMIT"})
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	model, _ := NewOpenVINO(socket, pinnedDigest)
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) {
		return chatlimit.Limits{PromptTokens: 20, ResponseTokens: 50}, nil
	})
	if _, err := model.Compare(t.Context(), pairFixture()); !errors.Is(err, errChatPromptLimit) || !checked {
		t.Fatalf("legacy runtime response: checked=%v, err=%v", checked, err)
	}
}

func TestManagedGraphPlansBatchesAgainstTheOperatorCap(t *testing.T) {
	const id = "openvino-npu.sample." + pinnedDigest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body tokenPlanChat
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			t.Errorf("invalid model request: %+v, %v", body, err)
			return
		}
		var data struct{ Sources []graphSource }
		if err := json.Unmarshal([]byte(body.Messages[1]["content"]), &data); err != nil {
			t.Errorf("invalid input: %v", err)
			return
		}
		if r.URL.Path != "/v1/chat/token-count" || body.MaxCompletionTokens != 120 {
			t.Errorf("unexpected preflight request: %s (%d response tokens)", r.URL.Path, body.MaxCompletionTokens)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": id, "input_tokens": 100 * len(data.Sources),
			"max_input_tokens": 5000, "max_completion_tokens": 120, "exact": true})
	}))
	defer server.Close()
	model, _ := NewSummaryOpenAICompatible(server.URL+"/v1", id, "", "en")
	model.SetChatLimits(func(context.Context, string) (chatlimit.Limits, error) {
		return chatlimit.Limits{PromptTokens: 800, ResponseTokens: 120}, nil
	})
	req := tokenPlanFixture()
	plan, err := model.PlanProcessGraphWithContext(t.Context(), req)
	if err != nil || len(plan.Batches) != 3 || plan.Partial {
		t.Fatalf("unexpected plan: %+v, %v", plan, err)
	}
	for _, batch := range plan.Batches {
		if len(batch.Sources) != 8 {
			t.Fatalf("want 8 whole sources per batch, got %d", len(batch.Sources))
		}
	}
	_, err = model.GenerateProcessGraphBatch(t.Context(), req)
	if !errors.Is(err, processgraph.ErrBatchTooLarge) {
		t.Fatalf("oversized batch should split: %v", err)
	}
}

func TestSettingsReadManagedProfileBudgetWithoutAnOverride(t *testing.T) {
	for _, provider := range []string{"ollama", "openvino-npu"} {
		t.Run(provider, func(t *testing.T) {
			id := provider + ".sample." + pinnedDigest
			available := true
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body compatibleChatRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/chat/token-count" || body.Model != id || body.MaxCompletionTokens != 0 || len(body.Messages) == 0 {
					t.Errorf("unexpected budget probe: %s %+v, %v", r.URL.Path, body, err)
				}
				if !available {
					w.WriteHeader(http.StatusNotImplemented)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"model": id, "input_tokens": 42, "max_input_tokens": 31744, "max_completion_tokens": 1024, "exact": provider == "openvino-npu"})
			}))
			defer server.Close()
			model, err := NewSummaryOpenAICompatible(server.URL+"/v1", id, "", "en")
			if err != nil {
				t.Fatal(err)
			}
			want := chatlimit.Budget{MaxPromptTokens: 31744, MaxResponseTokens: 1024}
			if provider == "ollama" {
				want.ContextTokens = 32768
				want.MaxPromptTokens = 32767
			}
			if got := model.ChatModel().Budget(t.Context()); got != want {
				t.Fatalf("profile budget %+v, want %+v", got, want)
			}
			available = false
			if got := model.ChatModel().Budget(t.Context()); got != (chatlimit.Budget{}) {
				t.Fatalf("unavailable budget: %+v", got)
			}
		})
	}
}

func TestSettingsReadDirectAdapterBudget(t *testing.T) {
	model, err := NewOllama("http://localhost:11434", "qwen2.5:7b", pinnedDigest)
	if err != nil {
		t.Fatal(err)
	}
	want := chatlimit.Budget{MaxPromptTokens: ollamaContextTokens - ollamaResponseTokens, MaxResponseTokens: ollamaResponseTokens}
	if got := model.ChatModel().Budget(t.Context()); got != want {
		t.Fatalf("direct Ollama: %+v", got)
	}
}
