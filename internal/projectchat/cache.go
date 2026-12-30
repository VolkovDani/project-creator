// Package projectchat contains the project assistant's source and action boundaries.
package projectchat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

type GenerationSettings struct {
	MaxTokens         int
	Temperature, TopP float64
	Seed              *int
}
type Message struct{ Role, Content string }

// ActionInputs contains only generation-relevant data. Credentials, request
// headers and timestamps do not belong in this structure.
type ActionInputs struct {
	Provider, Profile, ModelRevision, Protocol, PromptVersion, SchemaVersion string
	Permissions                                                              []string
	Tools                                                                    []ToolSpec
	Settings                                                                 GenerationSettings
	Messages                                                                 []Message
	Evidence                                                                 map[string]Evidence
	// Dependencies include inputs not cited in the final answer.
	Dependencies []Evidence
}

type dependencyBinding struct {
	Ref        Ref
	QuoteHash  string
	Start, End *int
}
type dependencyMetadata struct {
	Evidence     map[string]dependencyBinding
	Dependencies []dependencyBinding
}

func binding(e Evidence) dependencyBinding {
	sum := sha256.Sum256([]byte(e.Quote))
	return dependencyBinding{Ref: e.Ref, QuoteHash: hex.EncodeToString(sum[:]), Start: e.Start, End: e.End}
}

func metadata(in ActionInputs) dependencyMetadata {
	out := dependencyMetadata{Evidence: map[string]dependencyBinding{}, Dependencies: []dependencyBinding{}}
	for id, e := range in.Evidence {
		out.Evidence[id] = binding(e)
	}
	for _, e := range in.Dependencies {
		out.Dependencies = append(out.Dependencies, binding(e))
	}
	return out
}

func allEvidence(in ActionInputs) []Evidence {
	out := make([]Evidence, 0, len(in.Evidence)+len(in.Dependencies))
	ids := make([]string, 0, len(in.Evidence))
	for id := range in.Evidence {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		out = append(out, in.Evidence[id])
	}
	return append(out, in.Dependencies...)
}

// ActionFingerprint hashes a versioned canonical serialization. Map keys and
// permission sets are ordered; message, tool and dependency order is retained.
func ActionFingerprint(scope Scope, in ActionInputs) (string, error) {
	if scope.Workspace == "" || scope.ProjectID == "" || scope.ActorID == "" || scope.RightsRevision < 0 ||
		!nonblank(in.Provider, 256) || !nonblank(in.Profile, 512) || !nonblank(in.ModelRevision, 512) ||
		!nonblank(in.Protocol, 256) || !nonblank(in.PromptVersion, 256) || !nonblank(in.SchemaVersion, 256) ||
		in.Settings.MaxTokens < 1 || len(in.Messages) == 0 {
		return "", ErrInvalidAction
	}
	seen := map[string]bool{}
	for _, tool := range in.Tools {
		if _, ok := definition(tool.Name); !ok || seen[tool.Name] {
			return "", ErrInvalidAction
		}
		seen[tool.Name] = true
	}
	for _, m := range in.Messages {
		if !utf8.ValidString(m.Content) || strings.TrimSpace(m.Content) == "" {
			return "", ErrInvalidAction
		}
		switch m.Role {
		case "system", "user", "assistant", "tool":
		default:
			return "", ErrInvalidAction
		}
	}
	for id, e := range in.Evidence {
		if !nonblank(id, 128) || !validEvidence(e) || e.Ref.ProjectID != scope.ProjectID {
			return "", ErrInvalidCitation
		}
	}
	for _, e := range in.Dependencies {
		if !validEvidence(e) || e.Ref.ProjectID != scope.ProjectID {
			return "", ErrInvalidCitation
		}
	}
	perms := slices.Clone(in.Permissions)
	slices.Sort(perms)
	payload := struct {
		Format                                                                   int
		Scope                                                                    Scope
		Provider, Profile, ModelRevision, Protocol, PromptVersion, SchemaVersion string
		Permissions                                                              []string
		Tools                                                                    []ToolSpec
		Schema                                                                   map[string]any
		Settings                                                                 GenerationSettings
		Messages                                                                 []Message
		Bindings                                                                 dependencyMetadata
	}{1, scope, in.Provider, in.Profile, in.ModelRevision, in.Protocol, in.PromptVersion, in.SchemaVersion,
		perms, in.Tools, ActionSchema(in.Tools), in.Settings, in.Messages, metadata(in)}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", ErrInvalidAction
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type Cache struct {
	db     *sql.DB
	gate   *projectaccess.Gate
	ttl    time.Duration
	inputs ActionInputs
	now    func() time.Time
}

// NewActionCache binds the cache to the current request inputs. The caller must
// supply all input dependencies, including uncited ones.
func NewActionCache(db *sql.DB, gate *projectaccess.Gate, ttl time.Duration, in ActionInputs) *Cache {
	in.Permissions = slices.Clone(in.Permissions)
	in.Tools = slices.Clone(in.Tools)
	in.Messages = slices.Clone(in.Messages)
	if in.Settings.Seed != nil {
		v := *in.Settings.Seed
		in.Settings.Seed = &v
	}
	evidence := make(map[string]Evidence, len(in.Evidence))
	for id, e := range in.Evidence {
		evidence[id] = cloneEvidence(e)
	}
	in.Evidence = evidence
	in.Dependencies = slices.Clone(in.Dependencies)
	for i, e := range in.Dependencies {
		in.Dependencies[i] = cloneEvidence(e)
	}
	return &Cache{db: db, gate: gate, ttl: ttl, inputs: in, now: time.Now}
}

// resolve checks every input observation against the active source in the
// authorized transaction. Changed accessible sources miss; lost sources deny.
func (c *Cache) resolve(ctx context.Context, tx *sql.Tx, scope Scope, fp string) (bool, error) {
	expected, err := ActionFingerprint(scope, c.inputs)
	if err != nil {
		return false, err
	}
	if fp != expected {
		return false, ErrInvalidAction
	}
	current := true
	for _, e := range allEvidence(c.inputs) {
		var text string
		var version int
		err = tx.QueryRowContext(ctx, `SELECT text,version FROM active_requirements
			WHERE workspace=$1 AND project_id=$2 AND id=$3`, scope.Workspace, scope.ProjectID, e.Ref.ID).Scan(&text, &version)
		if errors.Is(err, sql.ErrNoRows) {
			return false, projectaccess.ErrUnavailable
		}
		if err != nil {
			return false, err
		}
		if version != e.Ref.Version {
			current = false
			continue
		}
		if e.Start != nil && e.End != nil {
			r := []rune(text)
			if *e.End > len(r) || string(r[*e.Start:*e.End]) != e.Quote {
				current = false
			}
		} else if !strings.Contains(text, e.Quote) {
			current = false
		}
	}
	return current, nil
}

func (c *Cache) validate(raw []byte) (Action, error) {
	action, err := DecodeAction(raw, c.inputs.Tools)
	if err != nil {
		return Action{}, err
	}
	if action.Kind == "answer" {
		if _, err = ValidateAnswer(Answer{Facts: action.Facts, Conclusions: action.Conclusions}, c.inputs.Evidence); err != nil {
			return Action{}, err
		}
	}
	return action, nil
}

func canonicalJSON(raw []byte) []byte {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return b
}

func (c *Cache) Lookup(ctx context.Context, scope Scope, fp string) (Action, bool, error) {
	var action Action
	hit := false
	err := c.gate.Read(ctx, projectaccess.ActorFromContext(ctx), scope.ProjectID, projectaccess.Source{Kind: projectaccess.ProjectSource},
		func(ctx context.Context, tx *sql.Tx, current Scope) error {
			if current != scope {
				return projectaccess.ErrScopeChanged
			}
			valid, err := c.resolve(ctx, tx, scope, fp)
			if err != nil || !valid {
				return err
			}
			var raw, meta []byte
			var created time.Time
			err = tx.QueryRowContext(ctx, `SELECT action,dependencies,created_at FROM project_chat_action_cache
				WHERE workspace=$1 AND project_id=$2 AND actor_id=$3 AND rights_revision=$4 AND fingerprint=$5`,
				scope.Workspace, scope.ProjectID, scope.ActorID, scope.RightsRevision, fp).Scan(&raw, &meta, &created)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if c.ttl > 0 && !c.now().Before(created.Add(c.ttl)) {
				return nil
			}
			expected, _ := json.Marshal(metadata(c.inputs))
			if !bytes.Equal(canonicalJSON(meta), canonicalJSON(expected)) {
				return nil
			}
			action, err = c.validate(raw)
			if err != nil {
				action = Action{}
				return nil
			}
			hit = true
			return nil
		})
	if err != nil {
		return Action{}, false, err
	}
	if err = c.recheckScope(ctx, scope); err != nil {
		return Action{}, false, err
	}
	return action, hit, nil
}

func (c *Cache) recheckScope(ctx context.Context, scope Scope) error {
	current, err := c.gate.Authorize(ctx, projectaccess.ActorFromContext(ctx), scope.ProjectID, projectaccess.Source{Kind: projectaccess.ProjectSource})
	if err != nil {
		return err
	}
	if current != scope {
		return projectaccess.ErrScopeChanged
	}
	return nil
}

func (c *Cache) PutValidated(ctx context.Context, scope Scope, fp string, action Action) error {
	return c.gate.Write(ctx, projectaccess.ActorFromContext(ctx), scope, projectaccess.Source{Kind: projectaccess.ProjectSource},
		func(ctx context.Context, tx *sql.Tx, _ Scope) error {
			valid, err := c.resolve(ctx, tx, scope, fp)
			if err != nil {
				return err
			}
			if !valid {
				return projectaccess.ErrScopeChanged
			}
			raw, err := json.Marshal(action)
			if err != nil {
				return ErrInvalidAction
			}
			checked, err := c.validate(raw)
			if err != nil {
				return err
			}
			raw, err = json.Marshal(checked)
			if err != nil {
				return ErrInvalidAction
			}
			meta, err := json.Marshal(metadata(c.inputs))
			if err != nil {
				return ErrInvalidAction
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO project_chat_action_cache
				(workspace,project_id,actor_id,rights_revision,fingerprint,action,dependencies,created_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8)
				ON CONFLICT(workspace,project_id,actor_id,rights_revision,fingerprint)
				DO UPDATE SET action=excluded.action,dependencies=excluded.dependencies,created_at=excluded.created_at`,
				scope.Workspace, scope.ProjectID, scope.ActorID, scope.RightsRevision, fp, raw, meta, c.now().UTC())
			return err
		})
}
