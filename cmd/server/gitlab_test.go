package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/analysis"
)

func TestGitLabRequiresExplicitSourcesAndLocalModel(t *testing.T) {
	env := map[string]string{}
	get := func(key string) string { return env[key] }
	if c, e := configuredGitLab(get, nil); e != nil || c != nil {
		t.Fatal("not disabled")
	}
	env["GITLAB_URL"] = "https://example.test"
	env["GITLAB_TOKEN"] = "private"
	env["PROJECT_CREATOR_GITLAB_PROJECTS"] = `{"p":["123","epic:1:2"]}`
	if _, e := configuredGitLab(get, nil); e == nil {
		t.Fatal("accepted missing local model")
	}
	m, err := analysis.NewOllama("http://localhost:11434", "test", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	c, e := configuredGitLab(get, m)
	if e != nil || len(c.Projects["p"]) != 2 {
		t.Fatal(e)
	}
	if c.At != "00:00" {
		t.Fatalf("default schedule is %s, want 00:00 UTC", c.At)
	}
	env["PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC"] = "23:45"
	if c, e = configuredGitLab(get, m); e != nil || c.At != "23:45" {
		t.Fatalf("UTC override ignored: %v", e)
	}
	env["PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC"] = "off"
	if c, e = configuredGitLab(get, m); e != nil || c.At != "" {
		t.Fatal(e)
	}
	for key, value := range map[string]string{"GITLAB_URL": "https://other.invalid/private", "GITLAB_TOKEN": "", "PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC": "25:00", "PROJECT_CREATOR_GITLAB_PROJECTS": `{"p":["../1"]}`} {
		old := env[key]
		env[key] = value
		if _, e = configuredGitLab(get, m); e == nil || strings.Contains(e.Error(), "private") {
			t.Fatal(key, e)
		}
		env[key] = old
	}
}

func TestGitLabUIOnlyBindings(t *testing.T) {
	env := map[string]string{"GITLAB_URL": "https://git.example", "GITLAB_TOKEN": "secret"}
	get := func(k string) string { return env[k] }
	model, _ := analysis.NewOllama("http://localhost:11434", "test", strings.Repeat("a", 64))
	if c, e := configuredGitLab(get, model); e != nil || c == nil || len(c.Projects) != 0 || c.At != "00:00" {
		t.Fatal("expected UI-only source setup", e)
	}
}

func TestGitLabSeparateWriter(t *testing.T) {
	env := map[string]string{"GITLAB_URL": "https://git.example", "GITLAB_TOKEN": "private-read", "GITLAB_WRITE_TOKEN": "private-write"}
	get := func(k string) string { return env[k] }
	model, _ := analysis.NewOllama("http://localhost:11434", "test", strings.Repeat("a", 64))
	if c, e := configuredGitLab(get, model); e != nil || c == nil || c.Writer == nil {
		t.Fatal("missing separate writer", e)
	}
	env["GITLAB_WRITE_TOKEN"] = "private-read"
	if _, e := configuredGitLab(get, model); e == nil || strings.Contains(e.Error(), "private") {
		t.Fatal("invalid credentials accepted")
	}
	delete(env, "GITLAB_WRITE_TOKEN")
	if c, e := configuredGitLab(get, model); e != nil || c == nil || c.Writer != nil {
		t.Fatal("expected read only connection")
	}
}

func TestGitLabSummaryLanguages(t *testing.T) {
	env := map[string]string{"GITLAB_URL": "https://git.example", "GITLAB_TOKEN": "secret"}
	get := func(k string) string { return env[k] }
	model, err := analysis.NewOllama("http://localhost:11434", "test", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	profile := func(csv string) string {
		t.Helper()
		env["PROJECT_CREATOR_SUMMARY_LANGUAGES"] = csv
		cfg, err := configuredGitLab(get, model)
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Model.GitLabProfile()
	}
	if profile("") != profile("ru,en") || profile("ru, de,ru") != profile("de,ru") {
		t.Error("equivalent language lists changed the profile")
	}
	if profile("ru") == profile("en") {
		t.Error("GitLab cache profile ignores configured languages")
	}
	for _, invalid := range []string{"ru,,en", "unknown"} {
		env["PROJECT_CREATOR_SUMMARY_LANGUAGES"] = invalid
		if _, err := configuredGitLab(get, model); err == nil {
			t.Errorf("accepted languages %q without a summary model", invalid)
		}
	}
}

func TestGitLabManagedReviewLanguage(t *testing.T) {
	const quote = "Permit guest checkout"
	const proposal = "Разрешить оформление заказа без регистрации."
	for _, compare := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct{ Messages []map[string]string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
				t.Errorf("unexpected chat request: %v", err)
				return
			}
			system := body.Messages[0]["content"]
			if !strings.Contains(system, "Russian (ru)") || strings.Contains(system, "English (en)") || strings.Contains(system, "JSON in the issue's language") {
				t.Errorf("missing Russian-only instructions for compare=%t", compare)
			}
			result := analysis.GitLabResult{Conflicts: []analysis.GitLabConflict{}, Question: "Какие товары доступны?"}
			if compare {
				result.Covered = []int{0}
			} else {
				result.Proposals = []analysis.GitLabProposal{{Text: proposal, Quote: quote}}
			}
			data, _ := json.Marshal(result)
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(data)}}}})
		}))
		t.Cleanup(server.Close)
		model, err := analysis.NewOpenAICompatible(server.URL+"/v1", "vllm.chat."+strings.Repeat("a", 64), "")
		if err != nil {
			t.Fatal(err)
		}
		env := map[string]string{"GITLAB_URL": "https://git.example", "GITLAB_TOKEN": "secret", "PROJECT_CREATOR_SUMMARY_LANGUAGES": "ru"}
		cfg, err := configuredGitLab(func(k string) string { return env[k] }, model)
		if err != nil {
			t.Fatal(err)
		}
		in := analysis.GitLabInput{Title: quote, CompareOnly: compare}
		if compare {
			in.Candidates = []analysis.GitLabProposal{{Text: proposal, Quote: quote}}
			in.Requirements = []analysis.Source{{ID: "r", Version: 1, Text: quote}}
		}
		got, err := cfg.Model.AnalyzeGitLab(t.Context(), in)
		if err != nil || got.Question != "Какие товары доступны?" || (!compare && (len(got.Proposals) != 1 || got.Proposals[0].Quote != quote || got.Proposals[0].Text != proposal)) {
			t.Fatalf("unexpected review: %+v, %v", got, err)
		}
	}
}
