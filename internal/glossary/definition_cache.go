package glossary

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// DefinitionSource identifies the authorized source at the time of the request.
type DefinitionSource struct {
	Workspace, ProjectID, ID string
	Version                  int
}

type DefinitionCache struct {
	db  *sql.DB
	ttl time.Duration
}

func NewDefinitionCache(db *sql.DB, ttl time.Duration) *DefinitionCache {
	return &DefinitionCache{db: db, ttl: ttl}
}

func definitionCacheKey(profile string, request DefinitionRequest) [32]byte {
	// The JSON encoding keeps the profile and all request fields distinct.
	key, _ := json.Marshal(struct {
		Profile string
		Request DefinitionRequest
	}{profile, request})
	return sha256.Sum256(key)
}

func (c *DefinitionCache) Get(ctx context.Context, source DefinitionSource, profile string, request DefinitionRequest) (DefinitionDraft, bool, error) {
	key := definitionCacheKey(profile, request)
	var draft DefinitionDraft
	err := c.db.QueryRowContext(ctx, `SELECT definition,hypothesis FROM glossary_definition_cache
		WHERE workspace=$1 AND project_id=$2 AND requirement_id=$3 AND source_version=$4 AND cache_key=$5
		  AND ($6::double precision=0 OR created_at>clock_timestamp()-$6*interval '1 second')`,
		source.Workspace, source.ProjectID, source.ID, source.Version, key[:], c.ttl.Seconds()).Scan(&draft.Text, &draft.Hypothesis)
	if errors.Is(err, sql.ErrNoRows) {
		return DefinitionDraft{}, false, nil
	}
	return draft, err == nil && draft.Valid(), err
}

func (c *DefinitionCache) Save(ctx context.Context, source DefinitionSource, profile string, request DefinitionRequest, draft DefinitionDraft) error {
	if !draft.Valid() {
		return errors.New("invalid glossary definition draft")
	}
	key := definitionCacheKey(profile, request)
	_, err := c.db.ExecContext(ctx, `INSERT INTO glossary_definition_cache(workspace,project_id,requirement_id,source_version,cache_key,definition,hypothesis)
		SELECT workspace,project_id,id,version,$5,$6,$7 FROM active_requirements
		WHERE workspace=$1 AND project_id=$2 AND id=$3 AND version=$4 AND text=$8
		ON CONFLICT(workspace,project_id,requirement_id,source_version,cache_key) DO UPDATE
		SET definition=excluded.definition,hypothesis=excluded.hypothesis,created_at=excluded.created_at`,
		source.Workspace, source.ProjectID, source.ID, source.Version, key[:], draft.Text, draft.Hypothesis, request.Text)
	return err
}
