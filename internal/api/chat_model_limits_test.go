package api

import (
	"context"
	"testing"

	"github.com/VolkovDani/project-creator/contracts"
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
