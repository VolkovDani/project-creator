package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/chatlimit"
)

type settingsTestSummarizer struct {
	apiSummaryGenerator
	lookup func(context.Context, string) (chatlimit.Limits, error)
}

func (*settingsTestSummarizer) ChatModel() chatlimit.Model {
	return chatlimit.Model{ID: "sample", Name: "Sample", Counting: "estimated", ReadBudget: func(context.Context) chatlimit.Budget {
		return chatlimit.Budget{MaxPromptTokens: 200, MaxResponseTokens: 64}
	}}
}
func (g *settingsTestSummarizer) SetChatLimits(lookup func(context.Context, string) (chatlimit.Limits, error)) {
	g.lookup = lookup
}

func TestModelManagerVLLMChatLimitsIntegration(t *testing.T) {
	binary := os.Getenv("MODELS_CONFIGURATOR_TEST_BIN")
	if binary == "" {
		t.Skip("set MODELS_CONFIGURATOR_TEST_BIN to run the cross-repository test")
	}
	type upstreamRequest struct {
		Completion int  `json:"max_completion_tokens"`
		Budget     *int `json:"thinking_token_budget"`
		Template   struct {
			EnableThinking *bool `json:"enable_thinking"`
		} `json:"chat_template_kwargs"`
	}
	calls := make(chan upstreamRequest, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
			return
		}
		var body upstreamRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		calls <- body
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": `{"summary":"Show saved reports to the user."}`},
		}}})
	}))
	defer upstream.Close()
	base, models := startTestManager(t, binary, []map[string]any{{
		"name": "test-vllm", "provider": "vllm", "base_url": upstream.URL + "/v1",
		"role": "chat", "model": "test-chat", "revision": "test-revision", "max_completion_tokens": 32768,
		"reasoning": map[string]int{"max_thinking_token_budget": 512, "default_thinking_token_budget": 64},
	}}, nil)
	if len(models) != 1 {
		t.Fatalf("unexpected model inventory: %+v", models)
	}
	model, err := analysis.NewSummaryOpenAICompatible(base, models[0].ID, "", "en")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a"}, Config{
		Summarizer: model, InstallationOwnerWorkspace: "a", DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if _, err := server.db.Exec(`INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at) VALUES('a','a','Name','Goal','','now','now')`); err != nil {
		t.Fatal(err)
	}
	query := summaryRequest(t, server, "token-a", `{chatModelLimits(projectId:"a"){models{maxResponseTokens supportsThinkingBudget maxThinkingTokenBudget defaultThinkingTokenBudget thinkingTokenBudget}}}`)
	if query["errors"] != nil {
		t.Fatal(query)
	}
	settings := query["data"].(map[string]any)["chatModelLimits"].(map[string]any)["models"].([]any)
	if len(settings) != 1 || settings[0].(map[string]any)["maxResponseTokens"] != float64(32768) {
		t.Fatalf("unexpected settings response: %v", query)
	}
	profile := settings[0].(map[string]any)
	if profile["supportsThinkingBudget"] != true || profile["maxThinkingTokenBudget"] != float64(512) || profile["defaultThinkingTokenBudget"] != float64(64) || profile["thinkingTokenBudget"] != nil {
		t.Fatalf("reasoning capability or initial override: %v", profile)
	}
	id := model.ChatModel().ID
	invalid := summaryRequest(t, server, "token-a", `mutation {setChatModelLimit(projectId:"a",modelId:"`+id+`",input:{responseTokens:32769}){model{id} fieldErrors{code}}}`)
	if invalid["errors"] != nil || len(invalid["data"].(map[string]any)["setChatModelLimit"].(map[string]any)["fieldErrors"].([]any)) != 1 {
		t.Fatalf("over-ceiling setting: %v", invalid)
	}
	valid := summaryRequest(t, server, "token-a", `mutation {setChatModelLimit(projectId:"a",modelId:"`+id+`",input:{responseTokens:20000}){model{responseTokens} fieldErrors{code}}}`)
	if valid["errors"] != nil || valid["data"].(map[string]any)["setChatModelLimit"].(map[string]any)["model"] == nil {
		t.Fatalf("valid setting: %v", valid)
	}
	if _, err := model.Summarize(t.Context(), analysis.Source{ID: "report", Version: 1, Text: "Show saved reports to the user."}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || (<-calls).Completion != 20000 {
		t.Fatal("vLLM did not receive the saved Project Creator setting")
	}
	for _, tt := range []struct {
		input   string
		enabled bool
		budget  int
	}{{"128", true, 128}, {"0", false, 0}, {"null", true, 64}} {
		mutation := fmt.Sprintf(`mutation {setChatModelLimit(projectId:"a",modelId:"%s",input:{responseTokens:1024,thinkingTokenBudget:%s}){model{id} fieldErrors{code}}}`, id, tt.input)
		response := summaryRequest(t, server, "token-a", mutation)
		if response["errors"] != nil || response["data"].(map[string]any)["setChatModelLimit"].(map[string]any)["model"] == nil {
			t.Fatalf("setting %s: %v", tt.input, response)
		}
		if tt.input == "128" {
			// Clients built against the previous schema still submit prompt and response limits.
			legacy := fmt.Sprintf(`mutation {setChatModelLimit(projectId:"a",modelId:"%s",input:{responseTokens:1024}){model{thinkingTokenBudget}}}`, id)
			result := summaryRequest(t, server, "token-a", legacy)
			if result["errors"] != nil || result["data"].(map[string]any)["setChatModelLimit"].(map[string]any)["model"].(map[string]any)["thinkingTokenBudget"] != float64(128) {
				t.Fatalf("legacy save lost reasoning setting: %v", result)
			}
		}
		if _, err := model.Summarize(t.Context(), analysis.Source{ID: "report", Version: 1, Text: "Show saved reports to the user."}); err != nil {
			t.Fatal(err)
		}
		got := <-calls
		if got.Completion != 1024 || got.Template.EnableThinking == nil || *got.Template.EnableThinking != tt.enabled {
			t.Fatalf("setting %s: unexpected upstream request %+v", tt.input, got)
		}
		if tt.enabled && (got.Budget == nil || *got.Budget != tt.budget) || !tt.enabled && got.Budget != nil {
			t.Fatalf("wrong upstream thinking budget for %s: %+v", tt.input, got.Budget)
		}
	}

}

func TestChatModelLimitAccessAndValidation(t *testing.T) {
	model := &settingsTestSummarizer{}
	server, err := NewConfigured(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"}, Config{
		Summarizer: model, InstallationOwnerWorkspace: "a", DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	for _, workspace := range []string{"a", "b"} {
		if _, err := server.db.Exec(`INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at) VALUES($1,$1,'Name','Goal','','now','now')`, workspace); err != nil {
			t.Fatal(err)
		}
	}
	query := `{chatModelLimits(projectId:"a"){canEdit models{id name counting roles promptTokens maxPromptTokens maxResponseTokens contextTokens}}}`
	mutation := `mutation {setChatModelLimit(projectId:"a",modelId:"sample",input:{promptTokens:100}){model{promptTokens} fieldErrors{code}}}`
	for _, q := range []string{query, mutation} {
		if got := summaryRequest(t, server, "token-b", q); got["errors"] == nil {
			t.Fatalf("cross-workspace access: %v", got)
		}
	}
	denied := summaryRequest(t, server, "token-b", `{chatModelLimits(projectId:"b"){canEdit models{id}}}`)
	if denied["errors"] != nil || denied["data"].(map[string]any)["chatModelLimits"].(map[string]any)["canEdit"] != false {
		t.Fatalf("non-owner settings: %v", denied)
	}
	if got := summaryRequest(t, server, "token-b", `mutation {setChatModelLimit(projectId:"b",modelId:"sample",input:{promptTokens:100}){model{id}}}`); got["errors"] == nil {
		t.Fatalf("non-owner write: %v", got)
	}
	if got := summaryRequest(t, server, "token-a", `mutation {setChatModelLimit(projectId:"a",modelId:"sample",input:{promptTokens:0}){fieldErrors{path code messageKey params{key value}}}}`); got["errors"] != nil || len(got["data"].(map[string]any)["setChatModelLimit"].(map[string]any)["fieldErrors"].([]any)) != 1 {
		t.Fatalf("validation: %v", got)
	}
	got := summaryRequest(t, server, "token-a", query)
	if got["errors"] != nil {
		t.Fatal(got)
	}
	listed := got["data"].(map[string]any)["chatModelLimits"].(map[string]any)["models"].([]any)[0].(map[string]any)
	if listed["maxPromptTokens"] != float64(200) || listed["maxResponseTokens"] != float64(64) || listed["contextTokens"] != nil {
		t.Fatalf("listed limits: %v", listed)
	}
	invalid := summaryRequest(t, server, "token-a", `mutation {setChatModelLimit(projectId:"a",modelId:"sample",input:{promptTokens:201,responseTokens:65}){model{id} fieldErrors{path code params{key value}}}}`)
	if invalid["errors"] != nil {
		t.Fatal(invalid)
	}
	payload := invalid["data"].(map[string]any)["setChatModelLimit"].(map[string]any)
	fields := payload["fieldErrors"].([]any)
	if payload["model"] != nil || len(fields) != 2 {
		t.Fatalf("over-budget settings: %v", payload)
	}
	for i, maxValue := range []float64{200, 64} {
		field := fields[i].(map[string]any)
		params := field["params"].([]any)
		if field["code"] != "INVALID_RANGE" || params[1].(map[string]any)["value"] != maxValue {
			t.Fatalf("range error: %v", field)
		}
	}
	if got := summaryRequest(t, server, "token-a", mutation); got["errors"] != nil {
		t.Fatal(got)
	}
	if got, err := model.lookup(context.Background(), "sample"); err != nil || got.PromptTokens != 100 || got.ResponseTokens != 0 {
		t.Fatalf("adapter lookup: %+v, %v", got, err)
	}
}
