package testcaseassistant

import "strings"

type Draft struct {
	Title         string      `json:"title"`
	Role          string      `json:"role"`
	InitialState  string      `json:"initialState"`
	Preconditions string      `json:"preconditions"`
	Steps         []DraftStep `json:"steps"`
	PassCriteria  []string    `json:"passCriteria"`
}

type DraftStep struct {
	Action      string     `json:"action"`
	Expectation string     `json:"expectation"`
	Question    string     `json:"question"`
	Citations   []Citation `json:"citations"`
}

func ValidateDraft(draft Draft, sources []Snapshot) error {
	if strings.TrimSpace(draft.Title) == "" || strings.TrimSpace(draft.Role) == "" ||
		strings.TrimSpace(draft.InitialState) == "" || len(draft.Steps) == 0 {
		return ErrInvalidReport
	}
	grounded := make(map[string]bool)
	for _, step := range draft.Steps {
		if strings.TrimSpace(step.Action) == "" || strings.TrimSpace(step.Expectation) == "" ||
			(len(step.Citations) == 0 && strings.TrimSpace(step.Question) == "") {
			return ErrInvalidReport
		}
		for _, cite := range step.Citations {
			if !hasCitation(sources, cite) {
				return ErrInvalidReport
			}
		}
		if len(step.Citations) > 0 {
			grounded[step.Expectation] = true
		}
	}
	for _, criterion := range draft.PassCriteria {
		if !grounded[criterion] {
			return ErrInvalidReport
		}
	}
	return nil
}
