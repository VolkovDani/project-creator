package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
)

func configuredGitLab(getenv func(string) string, generator analysis.Generator) (*gitlabreview.Config, error) {
	raw := getenv("PROJECT_CREATOR_GITLAB_PROJECTS")
	writeToken := getenv("GITLAB_WRITE_TOKEN")
	if raw == "" && getenv("GITLAB_URL") == "" && getenv("GITLAB_TOKEN") == "" && writeToken == "" {
		return nil, nil
	}
	model, ok := generator.(gitlabreview.Model)
	if !ok || model.GitLabProfile() == "" {
		return nil, errors.New("GitLab reviews require a local Ollama generator or local managed chat profile")
	}
	origin := strings.TrimSuffix(getenv("GITLAB_URL"), "/")
	client, err := gitlabreader.New(origin, getenv("GITLAB_TOKEN"))
	if err != nil {
		return nil, err
	}
	var projects map[string][]string
	invalid := errors.New("invalid PROJECT_CREATOR_GITLAB_PROJECTS mapping")
	if raw != "" && (json.Unmarshal([]byte(raw), &projects) != nil || len(projects) == 0) {
		return nil, invalid
	}
	for project, sources := range projects {
		if strings.TrimSpace(project) == "" || len(sources) == 0 {
			return nil, invalid
		}
		for _, source := range sources {
			if !gitlabreader.ValidSource(source) {
				return nil, invalid
			}
		}
		slices.Sort(sources)
		projects[project] = slices.Compact(sources)
	}
	at := getenv("PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC")
	switch at {
	case "":
		at = "00:00"
	case "off":
		at = ""
	default:
		if _, err := time.Parse("15:04", at); err != nil || len(at) != 5 {
			return nil, errors.New("expected PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC in HH:MM or off")
		}
	}
	cfg := &gitlabreview.Config{Origin: origin, Reader: client, Model: model, Projects: projects, At: at}
	if writeToken != "" {
		if writeToken == getenv("GITLAB_TOKEN") {
			return nil, errors.New("use separate credentials for GitLab reviews and comments")
		}
		writer, err := gitlabreader.New(origin, writeToken)
		if err != nil {
			return nil, err
		}
		cfg.Writer = writer
	}
	return cfg, nil
}
