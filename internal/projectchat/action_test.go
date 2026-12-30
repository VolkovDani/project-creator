package projectchat

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDecodeActionStrict(t *testing.T) {
	specs := DefaultToolSpecs()
	for _, raw := range []string{
		`{"kind":"tool","name":"semantic_search","args":{"query":"purchase","limit":3}}`,
		`{"kind":"ask","question":"Which order type?"}`,
		`{"kind":"answer","facts":[{"text":"Approval is required.","evidenceIDs":["E1"]}],"conclusions":["Check the approval path."]}`,
	} {
		a, err := DecodeAction([]byte(raw), specs)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = DecodeAction(b, specs); err != nil {
			t.Fatalf("round trip %s: %v", b, err)
		}
	}
	for _, raw := range []string{
		`{} {}`, `[]`, `null`, "```json\n{}\n```",
		`{"kind":"ask","kind":"ask","question":"q"}`,
		`{"kind":"tool","name":"semantic_search","args":{"query":"a","qu\u0065ry":"b","limit":1}}`,
		`{"kind":"tool","name":"semantic_search","args":{"query":"a","limit":1,"projectId":"p"}}`,
		`{"kind":"tool","name":"write_requirement","args":{}}`,
		`{"kind":"tool","name":"semantic_search","args":{"query":"a","limit":1},"question":"q"}`,
		`{"kind":"tool","name":"semantic_search","args":{"query":"a"}}`,
		`{"kind":"tool","name":"read_requirement","args":{"id":"r","start":1.5,"end":3}}`,
		`{"kind":"tool","name":"read_requirement","args":{"id":"r","start":null,"end":3}}`,
		`{"Kind":"ask","question":"q"}`,
		`{"kind":"ask","question":"  "}`,
	} {
		if _, err := DecodeAction([]byte(raw), specs); !errors.Is(err, ErrInvalidAction) {
			t.Fatalf("accepted %s: %v", raw, err)
		}
	}
	if _, err := DecodeAction([]byte(`{"kind":"tool","name":"semantic_search","args":{"query":"q","limit":1}}`), nil); !errors.Is(err, ErrInvalidAction) {
		t.Fatal(err)
	}
	if _, err := DecodeNativeToolCall("semantic_search", []byte(`{"query":"a","query":"b","limit":1}`), specs); !errors.Is(err, ErrInvalidAction) {
		t.Fatal(err)
	}
	if _, err := DecodeNativeToolCall("text_search", []byte(`{"query":"q","cursor":null}`), specs); err != nil {
		t.Fatal(err)
	}
}

func TestActionSchemaUsesAllowedTools(t *testing.T) {
	specs := DefaultToolSpecs()
	schema := ActionSchema(specs[:1])
	b, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err = json.Unmarshal(b, &value); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(b) || string(b) == "" {
		t.Fatal("invalid schema")
	}
	if containsString(string(b), "write_requirement") || containsString(string(b), "read_requirement") {
		t.Fatalf("unregistered tool in schema %s", b)
	}
	if _, err = DecodeAction([]byte(`{"kind":"tool","name":"read_requirement","args":{"id":"r","start":0,"end":1}}`), specs[:1]); !errors.Is(err, ErrInvalidAction) {
		t.Fatal(err)
	}
}
func containsString(s, sub string) bool { return strings.Contains(s, sub) }

func TestTextSearchActionSchemaLimits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  map[string]any
		valid bool
	}{
		{"missing cursor", map[string]any{"query": "a"}, false},
		{"empty cursor", map[string]any{"query": "a", "cursor": ""}, false},
		{"long cursor", map[string]any{"query": "a", "cursor": strings.Repeat("x", 8193)}, false},
		{"untrimmed query", map[string]any{"query": strings.Repeat(" ", 2000) + "x", "cursor": nil}, false},
		{"unicode boundary", map[string]any{"query": strings.Repeat("界", 2000), "cursor": nil}, true},
		{"unicode overflow", map[string]any{"query": strings.Repeat("界", 2001), "cursor": nil}, false},
		{"cursor boundary", map[string]any{"query": "a", "cursor": strings.Repeat("界", 8192)}, true},
		{"cursor unicode overflow", map[string]any{"query": "a", "cursor": strings.Repeat("界", 8193)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, err := json.Marshal(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			action, err := json.Marshal(map[string]any{"kind": "tool", "name": "text_search", "args": json.RawMessage(args)})
			if err != nil {
				t.Fatal(err)
			}
			_, jsonErr := DecodeAction(action, DefaultToolSpecs())
			_, nativeErr := DecodeNativeToolCall("text_search", args, DefaultToolSpecs())
			for _, err := range []error{jsonErr, nativeErr} {
				if tc.valid && err != nil || !tc.valid && !errors.Is(err, ErrInvalidAction) {
					t.Fatalf("valid=%v, error=%v", tc.valid, err)
				}
			}
		})
	}
}
