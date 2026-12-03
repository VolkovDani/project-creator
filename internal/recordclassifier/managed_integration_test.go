package recordclassifier

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise the decision wire contract against a binary built in the manager repository.
func TestManagedDecisionManagerIntegration(t *testing.T) {
	binary := os.Getenv("MODELS_CONFIGURATOR_TEST_BIN")
	if binary == "" {
		t.Skip("set MODELS_CONFIGURATOR_TEST_BIN to run the cross-repository decision test")
	}
	var calls atomic.Int32
	mock := testOllamaDecision(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		mock.ServeHTTP(w, r)
	}))
	defer upstream.Close()

	base, id := startDecisionManager(t, binary, map[string]string{
		"name": "decision-review", "provider": "ollama", "base_url": upstream.URL, "role": "decision", "model": Model, "digest": Digest,
	})
	managed, err := NewManaged(base, id, Model, Digest)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	want, err := direct.Classify(t.Context(), testManagedSource)
	if err != nil || len(want.Alternatives) != 17 {
		t.Fatalf("direct prediction %+v: %v", want, err)
	}
	got, err := managed.Classify(t.Context(), testManagedSource)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("managed prediction %+v: %v, want %+v", got, err, want)
	}

	before := calls.Load()
	got, err = managed.Classify(t.Context(), testManagedSource+" <mask>")
	if err != nil || got.Reason != "reserved_token" || len(got.Alternatives) != 0 || calls.Load() != before {
		t.Fatalf("reserved token reached upstream or lost its disposition: %+v: %v", got, err)
	}

	wrongDigest, err := NewManaged(base, id, Model, d3Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongDigest.Classify(t.Context(), testManagedSource); err == nil || calls.Load() != before {
		t.Fatal("wrong digest reached upstream or was accepted")
	}
}

func TestManagedVLLMDecisionManagerIntegration(t *testing.T) {
	binary := os.Getenv("MODELS_CONFIGURATOR_TEST_BIN")
	if binary == "" {
		t.Skip("set MODELS_CONFIGURATOR_TEST_BIN to run the cross-repository vLLM decision test")
	}
	const digest = "d6263ee1e006ad543b2ca2bc443d7defe3719c637f3db255dfec38dd17a27b4e"
	const revision = "0123456789abcdef0123456789abcdef01234567"
	t.Run("artifact digest", func(t *testing.T) {
		testVLLMDecisionManager(t, binary, map[string]string{"digest": digest}, digest)
	})
	t.Run("immutable revision", func(t *testing.T) {
		testVLLMDecisionManager(t, binary, map[string]string{"revision": revision}, "")
	})
}

func testVLLMDecisionManager(t *testing.T, binary string, identity map[string]string, digest string) {
	t.Helper()
	const model = "vllm-sr/d3-mini"
	var questions map[string]struct{ Wire testChoiceQuestion }
	if err := json.Unmarshal(flatQuestions, &questions); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{{"id": model, "object": "model", "max_model_len": 4096}}})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/systemone":
			var req struct {
				Model, State string
				Questions    map[string]testChoiceQuestion
			}
			call := calls.Add(1)
			axis := "semantic"
			if call == 2 {
				axis = "representation"
			}
			err := json.NewDecoder(r.Body).Decode(&req)
			q := req.Questions["classification"]
			if err != nil || req.Model != model || req.State != testManagedSource || len(req.Questions) != 1 || !reflect.DeepEqual(q, questions[axis].Wire) {
				t.Errorf("unexpected vLLM decision request: %+v, %v", req, err)
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"object": "structured_decision", "model": model,
				"answers": map[string]any{"classification": testDecisionAnswer(q)}, "usage": map[string]int{"input_tokens": 58, "output_tokens": 0}})
		default:
			t.Errorf("unexpected vLLM request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	profile := map[string]string{
		"name": "review", "provider": "vllm", "base_url": upstream.URL + "/v1", "role": "decision", "model": model,
	}
	maps.Copy(profile, identity)
	base, id := startDecisionManager(t, binary, profile)
	adapter, err := NewManaged(base, id, model, digest)
	if err != nil {
		t.Fatal(err)
	}
	got, err := adapter.Classify(t.Context(), testManagedSource)
	if err != nil || calls.Load() != 2 || got.Status != "needs_review" || got.Reason != "uncalibrated" || got.Semantic != "unknown" || got.Representation != "unknown" || len(got.Alternatives) != 17 {
		t.Fatalf("unexpected two-axis review: %+v (%d calls): %v", got, calls.Load(), err)
	}
	wrong, err := NewManaged(base, id, model, Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.Classify(t.Context(), testManagedSource); err == nil || calls.Load() != 2 {
		t.Fatal("mismatched artifact reached inference or was accepted")
	}
}

func startDecisionManager(t *testing.T, binary string, profile map[string]string) (string, string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"models": []map[string]string{profile}})
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := port.Addr().String()
	if err := port.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, binary, "-config", config, "-listen", address)
	cmd.Env = []string{}
	cmd.Env = append(cmd.Environ(), "MODELS_HISTORY_PATH="+filepath.Join(filepath.Dir(config), "history.jsonl"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	base := "http://" + address + "/v1"
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{}}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		res, err := client.Get(base + "/models")
		if err != nil {
			time.Sleep(30 * time.Millisecond)
			continue
		}
		var inventory struct {
			Data []struct{ ID, Role, Model string }
		}
		err = json.NewDecoder(res.Body).Decode(&inventory)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || len(inventory.Data) != 1 || inventory.Data[0].Role != "decision" || inventory.Data[0].Model != profile["model"] {
			t.Fatalf("unexpected manager inventory: %+v HTTP %d: %v", inventory, res.StatusCode, err)
		}
		return base, inventory.Data[0].ID
	}
	t.Fatalf("manager did not start at %s", address)
	return "", ""
}
