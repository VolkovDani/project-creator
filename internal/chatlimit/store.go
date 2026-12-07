// Package chatlimit manages installation-level chat model token overrides.
package chatlimit

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VolkovDani/project-creator/contracts"
)

type Model struct {
	ID, Name, Counting string
	Roles              []string
	ReadBudget         func(context.Context) Budget
}

// Budget describes the token limits and thinking controls reported by a profile.
// Zero token ceilings mean unavailable. With SupportsThinkingBudget alone, only off can be selected.
type Budget struct {
	MaxPromptTokens, MaxResponseTokens, ContextTokens int
	SupportsThinkingBudget                            bool
	MaxThinkingTokenBudget                            int
	DefaultThinkingTokenBudget                        *int
}

func (m Model) Budget(ctx context.Context) Budget {
	if m.ReadBudget == nil {
		return Budget{}
	}
	return m.ReadBudget(ctx)
}

type Limits struct {
	PromptTokens, ResponseTokens int
	ThinkingTokenBudget          *int // nil uses the profile default; zero disables thinking
}

type Configurable interface {
	ChatModel() Model
	SetChatLimits(func(context.Context, string) (Limits, error))
}

type Store struct {
	db     *sql.DB
	models []Model
	owner  string
}

var ErrUnavailable = errors.New("chat model settings unavailable")

func New(db *sql.DB, models []Model, owner string) *Store {
	return &Store{db: db, models: models, owner: owner}
}

func (s *Store) CanEdit(workspace string) bool {
	return s != nil && workspace != "" && workspace == s.owner
}

func (s *Store) Models() []Model { return s.models }

func (s *Store) Lookup(ctx context.Context, id string) (Limits, error) {
	return lookup(ctx, s.db, id)
}

func lookup(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (Limits, error) {
	var limits Limits
	err := db.QueryRowContext(ctx, `SELECT prompt_tokens,response_tokens,thinking_token_budget FROM chat_model_limits WHERE model_id=$1`, id).
		Scan(&limits.PromptTokens, &limits.ResponseTokens, &limits.ThinkingTokenBudget)
	if errors.Is(err, sql.ErrNoRows) {
		return Limits{}, nil
	}
	return limits, err
}

type Input struct {
	PromptTokens, ResponseTokens *int32
	ThinkingTokenBudget          *int32
	ClearThinkingTokenBudget     bool // distinguishes a clear from omission when ThinkingTokenBudget is nil
}

type FieldError struct {
	Field       string
	Unsupported bool
	Min, Max    int
}

type Settings struct {
	Model       Model
	Limits      Limits
	Budget      Budget
	FieldErrors []FieldError
}

func (s *Store) Set(ctx context.Context, workspace, id string, input Input) (Settings, error) {
	if !s.CanEdit(workspace) {
		return Settings{}, ErrUnavailable
	}
	for _, model := range s.models {
		if model.ID != id {
			continue
		}
		result := Settings{Model: model, Budget: model.Budget(ctx)}
		result.Limits.PromptTokens = result.override("promptTokens", input.PromptTokens, result.Budget.MaxPromptTokens)
		result.Limits.ResponseTokens = result.override("responseTokens", input.ResponseTokens, result.Budget.MaxResponseTokens)
		err := s.save(ctx, workspace, &result, input)
		return result, err
	}
	return Settings{}, ErrUnavailable
}

func (s *Settings) override(field string, value *int32, ceiling int) int {
	if value == nil {
		return 0
	}
	rules := contracts.ChatModelLimitRules()
	maximum := rules.MaxTokens
	if ceiling > 0 {
		maximum = min(maximum, ceiling)
	}
	s.checkRange(field, int(*value), rules.MinTokens, maximum)
	return int(*value)
}

func (s *Settings) checkRange(field string, value, minimum, maximum int) {
	if value < minimum || value > maximum {
		s.FieldErrors = append(s.FieldErrors, FieldError{Field: field, Min: minimum, Max: maximum})
	}
}

func (s *Settings) validateThinking(explicit bool) {
	tokens := s.Limits.ThinkingTokenBudget
	if tokens == nil {
		return
	}
	if explicit && !s.Budget.SupportsThinkingBudget {
		s.FieldErrors = append(s.FieldErrors, FieldError{Field: "thinkingTokenBudget", Unsupported: true})
		return
	}
	rules := contracts.ChatModelLimitRules()
	maximum := rules.MaxTokens
	if explicit {
		maximum = min(maximum, s.Budget.MaxThinkingTokenBudget)
	}
	for _, total := range []int{s.Budget.MaxResponseTokens, s.Limits.ResponseTokens} {
		if total > 0 {
			maximum = min(maximum, total-1)
		}
	}
	s.checkRange("thinkingTokenBudget", *tokens, rules.MinThinkingTokens, maximum)
}

func (s *Store) save(ctx context.Context, workspace string, settings *Settings, input Input) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil {
		return err
	}
	id := settings.Model.ID
	limits := &settings.Limits
	if input.ThinkingTokenBudget != nil {
		value := int(*input.ThinkingTokenBudget)
		limits.ThinkingTokenBudget = &value
	} else if !input.ClearThinkingTokenBudget {
		// Read inside the write lock so a concurrent override survives a legacy edit.
		current, err := lookup(ctx, tx, id)
		if err != nil {
			return err
		}
		limits.ThinkingTokenBudget = current.ThinkingTokenBudget
	}
	settings.validateThinking(input.ThinkingTokenBudget != nil)
	if len(settings.FieldErrors) > 0 {
		return nil
	}

	var result sql.Result
	if *limits == (Limits{}) {
		result, err = tx.ExecContext(ctx, `DELETE FROM chat_model_limits WHERE model_id=$1`, id)
	} else {
		result, err = tx.ExecContext(ctx, `INSERT INTO chat_model_limits(model_id,prompt_tokens,response_tokens,thinking_token_budget) VALUES($1,$2,$3,$4)
			ON CONFLICT(model_id) DO UPDATE SET prompt_tokens=excluded.prompt_tokens,response_tokens=excluded.response_tokens,thinking_token_budget=excluded.thinking_token_budget
			WHERE (chat_model_limits.prompt_tokens,chat_model_limits.response_tokens,chat_model_limits.thinking_token_budget)
			   IS DISTINCT FROM (excluded.prompt_tokens,excluded.response_tokens,excluded.thinking_token_budget)`, id, limits.PromptTokens, limits.ResponseTokens, limits.ThinkingTokenBudget)
	}
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO cache_events(id,workspace,keys) VALUES(md5(random()::text||clock_timestamp()::text),$1,ARRAY['chat-model-limits'])`, workspace); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1)`); err != nil {
		return err
	}
	return tx.Commit()
}
