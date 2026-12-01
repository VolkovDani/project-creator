package api

import "github.com/VolkovDani/project-creator/internal/chatlimit"

func configuredChatModels(cfg Config) ([]chatlimit.Model, []chatlimit.Configurable) {
	var models []chatlimit.Model
	var adapters []chatlimit.Configurable
	positions := make(map[string]int)
	for _, entry := range []struct {
		provider any
		role     string
	}{{cfg.Generator, "analysis"}, {cfg.Summarizer, "summaries"}} {
		adapter, ok := entry.provider.(chatlimit.Configurable)
		if !ok {
			continue
		}
		model := adapter.ChatModel()
		if model.ID == "" {
			continue
		}
		adapters = append(adapters, adapter)
		if pos, exists := positions[model.ID]; exists {
			models[pos].Roles = append(models[pos].Roles, entry.role)
			continue
		}
		model.Roles = []string{entry.role}
		positions[model.ID] = len(models)
		models = append(models, model)
	}
	return models, adapters
}
