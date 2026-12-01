package contracts

import (
	_ "embed"
	"encoding/json"
)

//go:embed test-case.json
var testCaseJSON []byte

type TestCaseConstraints struct {
	Version    int
	LengthUnit string
	Trim       string
	Fields     map[string]Rule
	Limits     map[string]int
}

func TestCaseRules() TestCaseConstraints {
	var c TestCaseConstraints
	if err := json.Unmarshal(testCaseJSON, &c); err != nil {
		panic(err)
	}
	if c.Version != 1 || c.LengthUnit != "unicode-code-points" || c.Trim != "ascii-space-tab-lf-cr" {
		panic("unsupported test case contract")
	}
	for _, field := range []string{"title", "productRole", "initialState", "preconditions", "action", "expectedOutcome", "criterion", "fieldId"} {
		rule := c.Fields[field]
		if rule.MaxLength < 1 || rule.Required != (field != "preconditions") {
			panic("invalid test case field constraints")
		}
	}
	for _, list := range []string{"steps", "passCriteria", "evidence", "coverage"} {
		if c.Limits[list] < 1 {
			panic("invalid test case list constraints")
		}
	}
	return c
}
