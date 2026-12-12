package main

import (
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
