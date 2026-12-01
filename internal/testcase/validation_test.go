package testcase

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSharedCaseFieldExamples(t *testing.T) {
	data, err := os.ReadFile("../../contracts/test-case.fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Field, Value, Normalized, Error string
	}
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for i, fixture := range fixtures {
		item := Case{
			Title: "Title", ProductRole: "Operator", InitialState: "Draft",
			Steps:        []Step{{ID: "s1", Action: "Submit", ExpectedOutcome: "Approval"}},
			PassCriteria: []Criterion{{ID: "c1", Text: "Pass"}},
		}
		input := map[string]*string{
			"title": &item.Title, "productRole": &item.ProductRole, "initialState": &item.InitialState,
			"preconditions": &item.Preconditions, "action": &item.Steps[0].Action,
			"expectedOutcome": &item.Steps[0].ExpectedOutcome, "criterion": &item.PassCriteria[0].Text,
		}[fixture.Field]
		if input == nil {
			t.Fatalf("fixture %d: unexpected field %q", i, fixture.Field)
		}
		*input = fixture.Value
		errors := validate(&item)
		var code string
		if len(errors) == 1 {
			code = errors[0].Code
		}
		if *input != fixture.Normalized || len(errors) > 1 || code != fixture.Error {
			t.Fatalf("fixture %d: got %q with errors %v, want %q with code %q", i, *input, errors, fixture.Normalized, fixture.Error)
		}
	}
}
