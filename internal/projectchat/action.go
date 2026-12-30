package projectchat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/rag"
)

var ErrInvalidAction = errors.New("invalid_action")

const maxActionBytes = 65536
const maxActionDepth = 8

type ToolSpec struct{ Name string }
type Fact struct {
	Evidence    []Evidence `json:"-"`
	Text        string     `json:"text"`
	EvidenceIDs []string   `json:"evidenceIDs"`
}
type Action struct {
	Kind, Name, Question string
	Args                 json.RawMessage
	Facts                []Fact
	Conclusions          []string
}

func (a Action) MarshalJSON() ([]byte, error) {
	switch a.Kind {
	case "tool":
		return json.Marshal(struct {
			Kind string          `json:"kind"`
			Name string          `json:"name"`
			Args json.RawMessage `json:"args"`
		}{a.Kind, a.Name, a.Args})
	case "ask":
		return json.Marshal(struct {
			Kind     string `json:"kind"`
			Question string `json:"question"`
		}{a.Kind, a.Question})
	case "answer":
		facts, conclusions := a.Facts, a.Conclusions
		if facts == nil {
			facts = []Fact{}
		}
		if conclusions == nil {
			conclusions = []string{}
		}
		return json.Marshal(struct {
			Kind        string   `json:"kind"`
			Facts       []Fact   `json:"facts"`
			Conclusions []string `json:"conclusions"`
		}{a.Kind, facts, conclusions})
	default:
		return nil, ErrInvalidAction
	}
}

func DefaultToolSpecs() []ToolSpec {
	return []ToolSpec{{"semantic_search"}, {"text_search"}, {"read_requirement"}}
}

type toolDefinition struct {
	schema   map[string]any
	validate func([]byte) bool
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}
func stringSchema(max int) map[string]any {
	return map[string]any{"type": "string", "minLength": 1, "maxLength": max}
}
func integerSchema(min, max int) map[string]any {
	return map[string]any{"type": "integer", "minimum": min, "maximum": max}
}
func arraySchema(items any, max int) map[string]any {
	return map[string]any{"type": "array", "items": items, "maxItems": max}
}

// Definitions are shared by schema generation and local tool validation.
func definition(name string) (toolDefinition, bool) {
	switch name {
	case "semantic_search":
		return toolDefinition{objectSchema(map[string]any{"query": stringSchema(2000), "limit": integerSchema(1, 20)}, "query", "limit"),
			func(b []byte) bool { _, err := ParseSemanticSearchInput(b); return err == nil }}, true
	case "text_search":
		return toolDefinition{objectSchema(map[string]any{"query": stringSchema(2000), "cursor": map[string]any{"anyOf": []any{stringSchema(8192), map[string]any{"type": "null"}}}}, "query", "cursor"),
			func(b []byte) bool {
				input, err := ParseTextSearchInput(b)
				if err != nil || utf8.RuneCountInString(input.Query) > 2000 {
					return false
				}
				var fields map[string]json.RawMessage
				if json.Unmarshal(b, &fields) != nil {
					return false
				}
				if _, ok := fields["cursor"]; !ok {
					return false
				}
				return input.Cursor == nil || (*input.Cursor != "" && utf8.RuneCountInString(*input.Cursor) <= 8192)
			}}, true
	case "read_requirement":
		return toolDefinition{objectSchema(map[string]any{"id": stringSchema(256), "start": integerSchema(0, 2147483647), "end": integerSchema(1, 2147483647)}, "id", "start", "end"),
			func(b []byte) bool {
				var v struct {
					ID    string `json:"id"`
					Start *int   `json:"start"`
					End   *int   `json:"end"`
				}
				var fields map[string]any
				if json.Unmarshal(b, &fields) != nil || !exact(fields, "id", "start", "end") || json.Unmarshal(b, &v) != nil {
					return false
				}
				return nonblank(v.ID, 256) && v.Start != nil && v.End != nil && *v.Start >= 0 && *v.End > *v.Start && *v.End <= 2147483647 && *v.End-*v.Start <= rag.MaxChunkRunes
			}}, true
	default:
		return toolDefinition{}, false
	}
}

func ActionSchema(allowed []ToolSpec) map[string]any {
	fact := objectSchema(map[string]any{"text": stringSchema(4000), "evidenceIDs": arraySchema(stringSchema(128), 16)}, "text", "evidenceIDs")
	variants := []any{
		objectSchema(map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"ask"}}, "question": stringSchema(2000)}, "kind", "question"),
		objectSchema(map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"answer"}}, "facts": arraySchema(fact, 20), "conclusions": arraySchema(stringSchema(4000), 20)}, "kind", "facts", "conclusions"),
	}
	seen := map[string]bool{}
	for _, spec := range allowed {
		def, ok := definition(spec.Name)
		if !ok || seen[spec.Name] {
			continue
		}
		seen[spec.Name] = true
		variants = append(variants, objectSchema(map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{"tool"}},
			"name": map[string]any{"type": "string", "enum": []string{spec.Name}}, "args": def.schema,
		}, "kind", "name", "args"))
	}
	return map[string]any{"type": "object", "anyOf": variants}
}

func nonblank(s string, max int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max
}
func exact(m map[string]any, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := m[key]; !ok {
			return false
		}
	}
	return true
}

// readJSON preserves key identity before decoding into any Go struct.
func readJSON(d *json.Decoder, depth int) (any, error) {
	if depth > maxActionDepth {
		return nil, ErrInvalidAction
	}
	t, err := d.Token()
	if err != nil {
		return nil, ErrInvalidAction
	}
	switch t {
	case json.Delim('{'):
		m := map[string]any{}
		for d.More() {
			key, err := d.Token()
			k, ok := key.(string)
			if err != nil || !ok || len(m) >= 16 {
				return nil, ErrInvalidAction
			}
			if _, ok = m[k]; ok {
				return nil, ErrInvalidAction
			}
			v, err := readJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			m[k] = v
		}
		end, err := d.Token()
		if err != nil || end != json.Delim('}') {
			return nil, ErrInvalidAction
		}
		return m, nil
	case json.Delim('['):
		a := []any{}
		for d.More() {
			if len(a) >= 64 {
				return nil, ErrInvalidAction
			}
			v, err := readJSON(d, depth+1)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return nil, ErrInvalidAction
		}
		return a, nil
	default:
		if _, ok := t.(json.Delim); ok {
			return nil, ErrInvalidAction
		}
		return t, nil
	}
}

func DecodeAction(raw []byte, allowed []ToolSpec) (Action, error) {
	invalid := func() (Action, error) { return Action{}, ErrInvalidAction }
	if len(raw) == 0 || len(raw) > maxActionBytes || !utf8.Valid(raw) {
		return invalid()
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	value, err := readJSON(d, 0)
	if err != nil {
		return invalid()
	}
	if _, err = d.Token(); err != io.EOF {
		return invalid()
	}
	m, ok := value.(map[string]any)
	if !ok {
		return invalid()
	}
	kind, ok := m["kind"].(string)
	if !ok {
		return invalid()
	}
	switch kind {
	case "tool":
		if !exact(m, "kind", "name", "args") {
			return invalid()
		}
		name, ok := m["name"].(string)
		if !ok {
			return invalid()
		}
		registered := false
		for _, spec := range allowed {
			if spec.Name == name {
				registered = true
				break
			}
		}
		def, ok := definition(name)
		if !registered || !ok {
			return invalid()
		}
		if _, ok = m["args"].(map[string]any); !ok {
			return invalid()
		}
		args, err := json.Marshal(m["args"])
		if err != nil || !def.validate(args) {
			return invalid()
		}
		return Action{Kind: kind, Name: name, Args: args}, nil
	case "ask":
		if !exact(m, "kind", "question") {
			return invalid()
		}
		q, ok := m["question"].(string)
		if !ok || !nonblank(q, 2000) {
			return invalid()
		}
		return Action{Kind: kind, Question: q}, nil
	case "answer":
		if !exact(m, "kind", "facts", "conclusions") {
			return invalid()
		}
		fs, ok := m["facts"].([]any)
		if !ok || len(fs) > 20 {
			return invalid()
		}
		cs, ok := m["conclusions"].([]any)
		if !ok || len(cs) > 20 || len(fs)+len(cs) == 0 {
			return invalid()
		}
		a := Action{Kind: kind, Facts: []Fact{}, Conclusions: []string{}}
		for _, v := range fs {
			f, ok := v.(map[string]any)
			if !ok || !exact(f, "text", "evidenceIDs") {
				return invalid()
			}
			text, ok := f["text"].(string)
			if !ok || !nonblank(text, 4000) {
				return invalid()
			}
			ids, ok := f["evidenceIDs"].([]any)
			if !ok || len(ids) == 0 || len(ids) > 16 {
				return invalid()
			}
			fact := Fact{Text: text, EvidenceIDs: []string{}}
			for _, v := range ids {
				id, ok := v.(string)
				if !ok || !nonblank(id, 128) {
					return invalid()
				}
				fact.EvidenceIDs = append(fact.EvidenceIDs, id)
			}
			a.Facts = append(a.Facts, fact)
		}
		for _, v := range cs {
			text, ok := v.(string)
			if !ok || !nonblank(text, 4000) {
				return invalid()
			}
			a.Conclusions = append(a.Conclusions, text)
		}
		return a, nil
	default:
		return invalid()
	}
}

// DecodeNativeToolCall applies the identical parser to a normalized native call.
func DecodeNativeToolCall(name string, args []byte, allowed []ToolSpec) (Action, error) {
	if len(args) > maxActionBytes {
		return Action{}, ErrInvalidAction
	}
	n, _ := json.Marshal(name)
	raw := []byte(`{"kind":"tool","name":` + string(n) + `,"args":` + string(args) + `}`)
	return DecodeAction(raw, allowed)
}
