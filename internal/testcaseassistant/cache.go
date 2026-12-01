package testcaseassistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type SQLCache struct {
	db  *sql.DB
	ttl time.Duration
}

func NewSQLCache(db *sql.DB, ttl time.Duration) *SQLCache {
	return &SQLCache{db: db, ttl: ttl}
}

func (c *SQLCache) Get(ctx context.Context, scope Scope, key string) (Result, bool, error) {
	var raw []byte
	err := c.db.QueryRowContext(ctx, `SELECT result FROM test_case_assistant_cache
		WHERE workspace=$1 AND project_id=$2 AND cache_key=$3
		AND ($4::float8=0 OR created_at > clock_timestamp()-$4::float8*interval '1 second')`,
		scope.Workspace, scope.ProjectID, key, c.ttl.Seconds()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, false, nil
	}
	if err != nil {
		return Result{}, false, err
	}
	var result Result
	if err := json.Unmarshal(raw, &result); err != nil {
		return Result{}, false, err
	}
	return result, true, nil
}

func (c *SQLCache) Save(ctx context.Context, scope Scope, key string, result Result) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = c.db.ExecContext(ctx, `INSERT INTO test_case_assistant_cache(workspace,project_id,cache_key,result)
		VALUES($1,$2,$3,$4) ON CONFLICT(workspace,project_id,cache_key)
		DO UPDATE SET result=excluded.result,created_at=excluded.created_at`, scope.Workspace, scope.ProjectID, key, raw)
	return err
}
