package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/rag"
)

// Exercise both remote providers through the application's GraphQL and worker paths.
func TestCompatibleProvidersWithoutLocalRuntime(t *testing.T) {
	exerciseCompatibleProviders(t, "")
}

// Enable with a binary built from the separate models-configurator repository.
func TestModelManagerWorkerIntegration(t *testing.T) {
	binary := os.Getenv("MODELS_CONFIGURATOR_TEST_BIN")
	if binary == "" {
		t.Skip("set MODELS_CONFIGURATOR_TEST_BIN to run the cross-repository pilot")
	}
	exerciseCompatibleProviders(t, binary)
}

func exerciseCompatibleProviders(t *testing.T, managerBinary string) {
	t.Helper()
	var calls atomic.Int64
	var rejectChat atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Model    string
			Input    []string
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/v1/embeddings":
			if req.Model != "embed" || r.Header.Get("Authorization") != "Bearer embedding-key" {
				t.Error("incorrect embedding configuration")
			}
			data := make([]map[string]any, len(req.Input))
			for i := range data {
				v := make([]float32, rag.Dimensions)
				v[0] = 1
				data[i] = map[string]any{"index": i, "embedding": v}
			}
			json.NewEncoder(w).Encode(map[string]any{"model": "embed", "data": data})
		case "/v1/chat/completions":
			if req.Model != "chat" || r.Header.Get("Authorization") != "Bearer generation-key" || len(req.Messages) < 2 {
				t.Error("incorrect chat configuration")
				return
			}
			if rejectChat.Load() {
				http.Error(w, "private provider detail with source and credentials", http.StatusTooManyRequests)
				return
			}
			input := []byte(req.Messages[1].Content)
			var pair analysis.Pair
			if err := json.Unmarshal(input, &pair); err != nil {
				t.Error(err)
				return
			}
			var content []byte
			if pair.Left.ID != "" {
				content, _ = json.Marshal(analysis.Finding{LeftID: pair.Left.ID, LeftVersion: pair.Left.Version, RightID: pair.Right.ID, RightVersion: pair.Right.Version, Verdict: "collision", Explanation: "Условия противоречат друг другу."})
			} else {
				var src analysis.Source
				if err := json.Unmarshal(input, &src); err != nil {
					t.Error(err)
					return
				}
				content, _ = json.Marshal(map[string]string{"summary": src.Text})
			}
			json.NewEncoder(w).Encode(map[string]any{"model": "chat", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(content)}}}})
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	base := provider.URL + "/v1"
	chat, embedding := "chat", "embed"
	generationKey, embeddingKey := "generation-key", "embedding-key"
	if managerBinary != "" {
		base, chat, embedding = startTestModelManager(t, managerBinary, base)
		generationKey, embeddingKey = "", ""
	}
	gen, err := analysis.NewOpenAICompatible(base, chat, generationKey)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := analysis.NewSummaryOpenAICompatible(base, chat, generationKey, "ru")
	if err != nil {
		t.Fatal(err)
	}
	embed, err := rag.NewOpenAICompatible(base, embedding, embeddingKey)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewWithSummaryProviders(testDatabase(t), map[string]string{"token-a": "a", "token-b": "b"}, embed, gen, sum)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.db.Exec(`INSERT INTO projects VALUES('p','a','P','G','','now','now');INSERT INTO requirements VALUES('r1','a','p','Оплата только картой.',1,'now','now'),('r2','a','p','Оплата только наличными.',1,'now','now')`); err != nil {
		t.Fatal(err)
	}
	waitForIndexQueueReady(t, s, "token-a", "p", 2)
	for _, id := range []string{"r1", "r2"} {
		row := waitAPISummary(t, s, "token-a", "p", id, "ready")
		if managerBinary != "" && !strings.Contains(row["provenance"].(string), chat) {
			t.Fatal("persisted summary is missing the managed model profile")
		}
	}
	authorized := func(q string) map[string]any { return summaryRequest(t, s, "token-a", q) }
	search := `{searchRequirements(projectId:"p",text:"Оплата",limit:5){requirementId}}`
	hits := authorized(search)
	if hits["errors"] != nil || len(hits["data"].(map[string]any)["searchRequirements"].([]any)) != 2 {
		t.Fatal(hits)
	}
	start := `mutation{startProjectAnalysis(projectId:"p",mode:"all"){id}}`
	if res := authorized(start); res["errors"] != nil {
		t.Fatal(res)
	}
	if run := waitAnalysis(t, authorized, "p"); run["collisionPairs"] != float64(1) {
		t.Fatal(run)
	}
	before := calls.Load()
	for _, q := range []string{search, start, `mutation{indexRequirement(projectId:"p",requirementId:"r1"){status}}`} {
		if res := summaryRequest(t, s, "token-b", q); res["errors"] == nil {
			t.Fatal("unauthorized operation", res)
		}
	}
	if calls.Load() != before {
		t.Fatal("unauthorized request invoked remote provider")
	}

	rejectChat.Store(true)
	if _, err := s.db.Exec(`INSERT INTO projects VALUES('failure','a','F','G','','now','now'); INSERT INTO requirements VALUES('f1','a','failure','Доставка по будням.',1,'now','now'),('f2','a','failure','Доставка по выходным.',1,'now','now')`); err != nil {
		t.Fatal(err)
	}
	const want = "PROVIDER_HTTP_429"
	if row := waitAPISummary(t, s, "token-a", "failure", "f1", "failed"); row["errorCode"] != want || row["text"] != "" {
		t.Fatalf("expected sanitized summary failure %s with empty text, got errorCode=%v", want, row["errorCode"])
	}
	if res := authorized(`mutation{startProjectAnalysis(projectId:"failure",mode:"all"){id}}`); res["errors"] != nil {
		t.Fatal(res)
	}
	run := waitAnalysis(t, authorized, "failure")
	pairs := run["pairs"].([]any)
	if run["status"] != "failed" || run["errorCode"] != want || len(pairs) != 1 || pairs[0].(map[string]any)["errorCode"] != want {
		t.Fatalf("expected sanitized run and pair failures %s, got %v", want, run)
	}
}
