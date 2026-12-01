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

// Budget contains independently usable ceilings. Zero denotes an unknown limit.
type Budget struct {
	MaxPromptTokens, MaxResponseTokens, ContextTokens int
}

func (m Model) Budget(ctx context.Context) Budget {
	if m.ReadBudget == nil {
		return Budget{}
	}
	return m.ReadBudget(ctx)
}

type Limits struct {
	PromptTokens, ResponseTokens int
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
	var limits Limits
	err := s.db.QueryRowContext(ctx, `SELECT prompt_tokens,response_tokens FROM chat_model_limits WHERE model_id=$1`, id).Scan(&limits.PromptTokens, &limits.ResponseTokens)
	if errors.Is(err, sql.ErrNoRows) {
		return Limits{}, nil
	}
	return limits, err
}

type RangeError struct {
	Field    string
	Min, Max int
}

type Settings struct {
	Model       Model
	Limits      Limits
	Budget      Budget
	RangeErrors []RangeError
}

func (s *Store) Set(ctx context.Context, workspace, id string, prompt, response *int32) (Settings, error) {
	if !s.CanEdit(workspace) {
		return Settings{}, ErrUnavailable
	}
	for _, model := range s.models {
		if model.ID != id {
			continue
		}
		result := Settings{Model: model, Budget: model.Budget(ctx)}
		result.Limits.PromptTokens = result.override("promptTokens", prompt, result.Budget.MaxPromptTokens)
		result.Limits.ResponseTokens = result.override("responseTokens", response, result.Budget.MaxResponseTokens)
		if len(result.RangeErrors) > 0 {
			return result, nil
		}
		return result, s.save(ctx, workspace, id, result.Limits)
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
	if int(*value) < rules.MinTokens || int(*value) > maximum {
		s.RangeErrors = append(s.RangeErrors, RangeError{Field: field, Min: rules.MinTokens, Max: maximum})
	}
	return int(*value)
}

func (s *Store) save(ctx context.Context, workspace, id string, limits Limits) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil {
		return err
	}
	var result sql.Result
	if limits == (Limits{}) {
		result, err = tx.ExecContext(ctx, `DELETE FROM chat_model_limits WHERE model_id=$1`, id)
	} else {
		result, err = tx.ExecContext(ctx, `INSERT INTO chat_model_limits(model_id,prompt_tokens,response_tokens) VALUES($1,$2,$3)
			ON CONFLICT(model_id) DO UPDATE SET prompt_tokens=excluded.prompt_tokens,response_tokens=excluded.response_tokens
			WHERE (chat_model_limits.prompt_tokens,chat_model_limits.response_tokens) IS DISTINCT FROM (excluded.prompt_tokens,excluded.response_tokens)`, id, limits.PromptTokens, limits.ResponseTokens)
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
