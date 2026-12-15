package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/rag"
)

// The server discovers optional inference interfaces by type assertion. A method
// added to a direct adapter must also be available on its managed counterpart.
func TestManagedAdaptersCoverOllamaInterfaces(t *testing.T) {
	for _, role := range []struct {
		name            string
		direct, managed any
	}{
		{"generation", (*analysis.Ollama)(nil), (*analysis.OpenAICompatible)(nil)},
		{"summaries", (*analysis.SummaryOllama)(nil), (*analysis.SummaryOpenAICompatible)(nil)},
		{"embeddings", (*rag.Ollama)(nil), (*rag.OpenAICompatible)(nil)},
	} {
		t.Run(role.name, func(t *testing.T) {
			direct, managed := reflect.ValueOf(role.direct), reflect.ValueOf(role.managed)
			for i := 0; i < direct.NumMethod(); i++ {
				name := direct.Type().Method(i).Name
				method := managed.MethodByName(name)
				if !method.IsValid() || method.Type() != direct.Method(i).Type() {
					t.Errorf("%s lacks %s%s", managed.Type(), name, direct.Method(i).Type())
				}
			}
		})
	}
}

func TestModelManagerVLLMChatCapabilities(t *testing.T) {
	t.Run("manager HTTP contract", func(t *testing.T) {
		exerciseModelManagerVLLMChatCapabilities(t, "")
	})
	if binary := os.Getenv("MODELS_CONFIGURATOR_TEST_BIN"); binary != "" {
		t.Run("manager binary", func(t *testing.T) {
			exerciseModelManagerVLLMChatCapabilities(t, binary)
		})
	}
}

func exerciseModelManagerVLLMChatCapabilities(t *testing.T, binary string) {
	t.Helper()
	database := testDatabase(t)
	var mu sync.Mutex
	calls := map[string]int{}
	stubModels := []testManagerModel{
		{ID: "vllm.chat." + strings.Repeat("a", 64), Role: "chat"},
		{ID: "vllm.embedding." + strings.Repeat("b", 64), Role: "embeddings"},
	}
	chatModel, embeddingModel := "fixture-nemotron", "fixture-bge"
	if binary == "" {
		chatModel, embeddingModel = stubModels[0].ID, stubModels[1].ID
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if binary == "" && r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
			data := make([]map[string]string, 0, len(stubModels))
			for _, model := range stubModels {
				data = append(data, map[string]string{"id": model.ID, "object": "model", "provider": "vllm", "role": model.Role})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
			return
		}
		var request struct {
			Model    string
			Input    []string
			Messages []struct{ Content string }
			Format   struct {
				Type       string
				JSONSchema struct {
					Strict bool
					Schema struct{ Properties map[string]json.RawMessage }
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected provider request %s %s: %v", r.Method, r.URL.Path, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/v1/embeddings" && request.Model == embeddingModel {
			data := make([]map[string]any, len(request.Input))
			for i := range data {
				vector := make([]float32, rag.Dimensions)
				vector[0] = 1
				data[i] = map[string]any{"index": i, "embedding": vector}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": request.Model, "data": data})
			return
		}
		if request.Model != chatModel || len(request.Messages) != 2 || request.Format.Type != "json_schema" || !request.Format.JSONSchema.Strict {
			t.Errorf("unexpected %s request to model %q", r.URL.Path, request.Model)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if binary == "" && r.URL.Path == "/v1/chat/token-count" {
			mu.Lock()
			calls["token count"]++
			mu.Unlock()
			w.WriteHeader(http.StatusNotImplemented)
			_, _ = w.Write([]byte(`{"error":{"message":"token counting is unavailable for this profile or token budget","code":"TOKEN_COUNT_UNSUPPORTED"}}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected upstream route: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		operation, content := managedVLLMCapabilityReply(t, request.Format.JSONSchema.Schema.Properties, request.Messages[0].Content, request.Messages[1].Content)
		mu.Lock()
		calls[operation]++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"model": request.Model, "choices": []any{map[string]any{
			"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": content},
		}}})
	}))
	defer provider.Close()
	base, models := provider.URL+"/v1", stubModels
	if binary != "" {
		base, models = startTestManager(t, binary, []map[string]string{
			{"name": "chat", "provider": "vllm", "base_url": base, "role": "chat", "model": chatModel, "revision": "fixture-1"},
			{"name": "embedding", "provider": "vllm", "base_url": base, "role": "embeddings", "model": embeddingModel, "revision": "fixture-1"},
		}, nil)
	}
	profiles := map[string]string{}
	for _, model := range models {
		profiles[model.Role] = model.ID
	}
	if !strings.HasPrefix(profiles["chat"], "vllm.") || !strings.HasPrefix(profiles["embeddings"], "vllm.") {
		t.Fatalf("expected managed vLLM inventory, got %+v", models)
	}
	generator, err := analysis.NewOpenAICompatible(base, profiles["chat"], "")
	if err != nil {
		t.Fatal(err)
	}
	summarizer, err := analysis.NewSummaryOpenAICompatible(base, profiles["chat"], "", "en")
	if err != nil {
		t.Fatal(err)
	}
	embedder, err := rag.NewOpenAICompatible(base, profiles["embeddings"], "")
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewConfigured(database, map[string]string{"token-a": "a", "token-b": "b"}, Config{
		Generator: generator, Summarizer: summarizer, Embedder: embedder, SummaryMinSourceChars: 1,
		DefaultAnalysisThreshold: contracts.AnalysisConstraints().DefaultThreshold,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if _, err := server.db.Exec(`
		INSERT INTO projects VALUES('p','a','P','G','','now','now');
		INSERT INTO requirements VALUES
			('release','a','p','Operator releases the request immediately.',1,'then','then'),
			('receipt','a','p','The system prints a receipt for each completed sale. QA means Quality Assurance.',1,'now','now');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version,model)
			VALUES('release','a','p',1,1,'business_rule','statement','confirmed','user','2',''),
			('receipt','a','p',1,1,'functional_requirement','statement','suggested','model','2','fixture');
		UPDATE requirements SET version=2,text='Operator submits the release for approval.' WHERE id='release';
		INSERT INTO requirement_text_revisions(requirement_id,version,text,created_at)
			VALUES('release',2,'Operator submits the release for approval.','now');
		INSERT INTO requirement_classifications(requirement_id,workspace,project_id,revision,text_version,semantic_type,representation_type,status,source,rules_version,model)
			VALUES('release','a','p',2,2,'business_rule','statement','confirmed','user','2','');
		INSERT INTO requirement_effective_revisions(workspace,project_id,requirement_id,version,classification_revision,activation_revision)
			VALUES('a','p','release',2,2,2);
		INSERT INTO requirement_effective_revision_history(workspace,project_id,requirement_id,version,classification_revision,activation_revision,previous_version,previous_classification_revision)
			VALUES('a','p','release',2,2,2,1,1);
		INSERT INTO test_cases(workspace,project_id,id,revision,title,product_role,initial_state,preconditions,steps,pass_criteria) VALUES
			('a','p','operator',4,'Release','Operator','Draft','Assigned',
			 '[{"ID":"release","Action":"Release request","ExpectedOutcome":"Release now","Evidence":[]}]', '[]');
		INSERT INTO test_case_coverage(workspace,project_id,case_id,requirement_id) VALUES('a','p','operator','release');
	`); err != nil {
		t.Fatal(err)
	}
	request := func(query string) map[string]any { return summaryRequest(t, server, "token-a", query) }
	call := func(token, query, field, status string) map[string]any {
		t.Helper()
		out := summaryRequest(t, server, token, query)
		data, _ := out["data"].(map[string]any)
		payload, _ := data[field].(map[string]any)
		if out["errors"] != nil || payload["status"] != status {
			t.Fatalf("%s: wanted %s, got %v", field, status, out)
		}
		return payload
	}
	waitForIndexQueueReady(t, server, "token-a", "p", 2)
	if row := waitAPISummary(t, server, "token-a", "p", "receipt", "ready"); !strings.Contains(row["provenance"].(string), profiles["chat"]) {
		t.Fatalf("missing managed summary provenance: %v", row)
	}
	if out := request(`mutation{startProjectAnalysis(projectId:"p",mode:"all"){id}}`); out["errors"] != nil {
		t.Fatal(out)
	}
	if run := waitAnalysis(t, request, "p"); run["compatiblePairs"] != float64(1) {
		t.Fatalf("managed pair analysis: %v", run)
	}
	reviewer, err := analysis.NewGitLabModel(generator, "ru")
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := reviewer.AnalyzeGitLab(t.Context(), analysis.GitLabInput{Title: "Notify operators"})
	if err != nil || len(reviewed.Proposals) != 1 || reviewed.Proposals[0].Text != "Уведомить операторов" || reviewed.Proposals[0].Quote != "Notify operators" {
		t.Fatalf("managed GitLab review: %+v %v", reviewed, err)
	}
	const graphStart = `mutation{startProcessGraph(input:{projectId:"p",keyword:"Operator"}){status run{id revision total}}}`
	call("token-b", graphStart, "startProcessGraph", "not_found")
	started := call("token-a", graphStart, "startProcessGraph", "ready")
	run := started["run"].(map[string]any)
	if run["total"] != float64(1) {
		t.Fatalf("managed vLLM graph plan: %v", started)
	}
	batch := fmt.Sprintf(`mutation{processGraphBatch(input:{projectId:"p",runId:%q,revision:%d}){status draft{edges{kind}}}}`, run["id"], int(run["revision"].(float64)))
	call("token-a", batch, "processGraphBatch", "suggested")
	const explain = `mutation{explainRequirementClassification(input:{projectId:"p",requirementId:"receipt",textVersion:1,revision:1,suggestionRevision:1,semanticType:"functional_requirement",representationType:"statement",locale:"en"}){status result{meaning{verdict} form{verdict}}}}`
	call("token-b", explain, "explainRequirementClassification", "stale")
	call("token-a", explain, "explainRequirementClassification", "ready")
	qaStart := len("The system prints a receipt for each completed sale. ")
	definition := fmt.Sprintf(`mutation{suggestGlossaryDefinition(input:{projectId:"p",sourceId:"receipt",sourceVersion:1,start:%d,end:%d,name:""}){status definition}}`, qaStart, qaStart+len("QA"))
	call("token-b", definition, "suggestGlossaryDefinition", "stale")
	for i := 0; i < 2; i++ {
		got := call("token-a", definition, "suggestGlossaryDefinition", "suggested")
		if got["definition"] != "Quality Assurance" {
			t.Fatalf("managed glossary definition: %v", got)
		}
	}
	const draft = `mutation{requestTestCaseAssistance(input:{projectId:"p",requirementId:"release",mode:DRAFT,locale:"en"}){status draft{steps{citations{requirementId version}}}}}`
	call("token-b", draft, "requestTestCaseAssistance", "unavailable")
	call("token-a", draft, "requestTestCaseAssistance", "ready")
	const review = `mutation{requestTestCaseAssistance(input:{projectId:"p",caseId:"operator",mode:REVIEW,locale:"en"}){status findings{fieldId status}}}`
	call("token-a", review, "requestTestCaseAssistance", "ready")
	const impact = `mutation{startTestCaseImpact(projectId:"p",requirementId:"release",locale:"en"){status report{edits{before after}}}}`
	result := call("token-a", impact, "startTestCaseImpact", "ready")
	edits := result["report"].(map[string]any)["edits"].([]any)
	if len(edits) != 1 || edits[0].(map[string]any)["after"] != "Submit for approval" {
		t.Fatalf("managed testcase impact: %v", result)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["summary"] == 0 {
		t.Error("summary did not reach managed vLLM")
	}
	if binary == "" && calls["token count"] == 0 {
		t.Error("no operation exercised the managed vLLM token-count fallback")
	}
	for _, operation := range []string{"gitlab", "pair", "graph", "explanation meaning", "explanation form", "glossary", "testcase draft", "testcase review", "testcase impact"} {
		if calls[operation] != 1 {
			t.Errorf("%s reached managed vLLM %d times, want one", operation, calls[operation])
		}
	}
}

func managedVLLMCapabilityReply(t *testing.T, fields map[string]json.RawMessage, system, user string) (string, string) {
	t.Helper()
	switch {
	case fields["conflicts"] != nil && fields["proposals"] != nil:
		if !strings.Contains(system, "Russian (ru)") || strings.Contains(system, "English (en)") {
			t.Error("managed review did not receive the configured language")
		}
		return "gitlab", `{"conflicts":[],"proposals":[{"text":"Уведомить операторов","quote":"Notify operators","noteId":0,"question":"","requirementId":""}],"question":""}`
	case fields["summary"] != nil:
		var source analysis.Source
		if err := json.Unmarshal([]byte(user), &source); err != nil || source.Text == "" {
			t.Errorf("unexpected summary source: %v", err)
		}
		return "summary", fmt.Sprintf(`{"summary":%q}`, source.Text)
	case fields["leftId"] != nil:
		var pair analysis.Pair
		if err := json.Unmarshal([]byte(user), &pair); err != nil || pair.Left.ID == "" || pair.Right.ID == "" {
			t.Errorf("unexpected comparison input: %v", err)
		}
		body, _ := json.Marshal(analysis.Finding{LeftID: pair.Left.ID, LeftVersion: pair.Left.Version, RightID: pair.Right.ID, RightVersion: pair.Right.Version,
			Verdict: "compatible", Explanation: "The two requirements describe different actions."})
		return "pair", string(body)
	case fields["r"] != nil:
		return "graph", `{"r":[{"a":"Operator","b":"submits the release for approval","c":"","k":"performs","p":[1],"x":"actor","y":"action"}]}`
	case fields["assessment"] != nil:
		operation, criterion := "explanation meaning", "system_behavior"
		if strings.Contains(system, `"axis":"form"`) {
			operation, criterion = "explanation form", "declarative_assertion_or_directive"
		}
		return operation, fmt.Sprintf(`{"assessment":{"verdict":"fits","reason":"The source states this behavior.","criteria":{%q:{"status":"present","evidence":1,"note":"The wording supports this."}}},"questions":[],"wording":"","limitations":"One requirement was assessed."}`, criterion)
	case fields["definition"] != nil && fields["evidence"] != nil:
		return "glossary", `{"definition":"Quality Assurance","evidence":"QA means Quality Assurance."}`
	case fields["steps"] != nil:
		return "testcase draft", `{"title":"Submit a release","role":"Operator","initialState":"Draft","preconditions":"Assigned","steps":[{"action":"Submit the release","expectation":"Pending approval","question":"","refs":[1]}]}`
	case fields["findings"] != nil:
		return "testcase review", `{"findings":{"expectation:release":{"status":"discrepancy","otherFieldId":"","role":"Operator","state":"Draft","preconditions":"Assigned","reason":"The current rule requires approval.","proposal":"Submit for approval","question":"","refs":[1]}}}`
	case fields["edits"] != nil:
		return "testcase impact", `{"edits":[{"fieldId":"expectation:release","after":"Submit for approval","reason":"The approval rule changed.","previousRef":1,"effectiveRef":2}]}`
	default:
		t.Error("managed vLLM received an unexpected structured output schema")
		return "unexpected", `{}`
	}
}
