package contracts

import (
	_ "embed"
	"encoding/json"
)

//go:embed chat-model-limits.json
var chatModelLimitsJSON []byte

type ChatModelLimitConstraints struct {
	MinTokens         int
	MinThinkingTokens int
	MaxTokens         int
}

func ChatModelLimitRules() ChatModelLimitConstraints {
	var rules ChatModelLimitConstraints
	if err := json.Unmarshal(chatModelLimitsJSON, &rules); err != nil {
		panic(err)
	}
	return rules
}
