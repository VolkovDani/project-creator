package analysis

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VolkovDani/project-creator/internal/glossary"
)

func TestManagedGlossaryDefinition(t *testing.T) {
	const model = "vllm.nemotron." + pinnedDigest
	const source = "Quality Assurance (QA) checks releases."
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Request-Category") != "glossary_definition" {
			t.Error("missing glossary category")
		}
		var body compatibleChatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || body.Model != model || body.ResponseFormat.JSONSchema.Name != "glossary_definition" || body.MaxCompletionTokens != 0 {
			t.Errorf("unexpected glossary call: %s %s %s %d", r.URL.Path, body.Model, body.ResponseFormat.JSONSchema.Name, body.MaxCompletionTokens)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": `{"definition":"Quality Assurance","evidence":"Quality Assurance (QA) checks releases."}`}}}})
	}))
	defer server.Close()
	req := glossary.DefinitionRequest{Text: source, Start: 19, End: 21, Abbreviation: "QA"}
	for _, tc := range []struct {
		base, model string
		enabled     bool
	}{{server.URL + "/v1", model, true}, {server.URL + "/v1", "external-model", false}, {"https://external.example/v1", model, false}} {
		s, err := NewSummaryOpenAICompatible(tc.base, tc.model, "", "en")
		if err != nil {
			t.Fatal(err)
		}
		var provider glossary.DefinitionGenerator = s
		if (provider.DefinitionProfile() != "") != tc.enabled {
			t.Fatalf("incorrect availability for %s / %s", tc.base, tc.model)
		}
		draft, err := provider.SuggestDefinition(t.Context(), req)
		if tc.enabled && (err != nil || draft.Text != "Quality Assurance" || draft.Hypothesis) {
			t.Fatalf("draft=%+v err=%v", draft, err)
		}
		if !tc.enabled && err == nil {
			t.Fatal("unsupported endpoint accepted glossary data")
		}
	}
	if calls != 1 {
		t.Fatalf("made %d model calls, want 1", calls)
	}
}
