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

func ValidOverride(tokens int) bool {
	rules := contracts.ChatModelLimitRules()
	return tokens >= rules.MinTokens && tokens <= rules.MaxTokens
}

func (s *Store) Set(ctx context.Context, workspace, id string, limits Limits) error {
	if !s.CanEdit(workspace) {
		return ErrUnavailable
	}
	for _, model := range s.models {
		if model.ID == id {
			return s.save(ctx, workspace, id, limits)
		}
	}
	return ErrUnavailable
}

func (s *Store) save(ctx context.Context, workspace, id string, limits Limits) error {
	if (limits.PromptTokens != 0 && !ValidOverride(limits.PromptTokens)) ||
		(limits.ResponseTokens != 0 && !ValidOverride(limits.ResponseTokens)) {
		return ErrUnavailable
	}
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
