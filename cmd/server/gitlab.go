package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // The scratch runtime contains no system zoneinfo.

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/gitlabreader"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
)

func configuredGitLab(getenv func(string) string, generator analysis.Generator) (*gitlabreview.Config, error) {
	raw := getenv("PROJECT_CREATOR_GITLAB_PROJECTS")
	if raw == "" {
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
	if json.Unmarshal([]byte(raw), &projects) != nil || len(projects) == 0 {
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
	at := getenv("PROJECT_CREATOR_GITLAB_TIME")
	switch at {
	case "":
		at = "02:00"
	case "off":
		at = ""
	default:
		if _, err := time.Parse("15:04", at); err != nil || len(at) != 5 {
			return nil, errors.New("expected PROJECT_CREATOR_GITLAB_TIME in HH:MM or off")
		}
	}
	tz := getenv("PROJECT_CREATOR_GITLAB_TZ")
	if tz == "" {
		tz = "Europe/Berlin"
	}
	zone, err := time.LoadLocation(tz)
	if err != nil || tz == "Local" {
		return nil, errors.New("invalid PROJECT_CREATOR_GITLAB_TZ")
	}
	return &gitlabreview.Config{Origin: origin, Reader: client, Model: model, Projects: projects, At: at, Zone: zone}, nil
}
