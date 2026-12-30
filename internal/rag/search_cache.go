package rag

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"github.com/VolkovDani/project-creator/internal/infermeta"
)

// The profile identifies the model and preprocessing. Don't retain raw queries,
// pagination parameters or hits: only the embedding is reusable.
func (s *Service) searchVector(ctx context.Context, workspace, project, profile, text string) (string, error) {
	hash := sha256.Sum256([]byte("query-v1\x00" + text))
	var cached string
	err := s.db.QueryRowContext(ctx, `SELECT embedding::text FROM search_embedding_cache
 WHERE workspace=$1 AND project_id=$2 AND profile=$3 AND query_hash=$4
 AND ($5::double precision=0 OR created_at>statement_timestamp()-$5*interval '1 second')`,
		workspace, project, profile, hash[:], s.searchTTL.Seconds()).Scan(&cached)
	if err == nil {
		return cached, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", errStorage
	}

	embedCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var vectors [][]float32
	err = s.withInference(embedCtx, true, func() error {
		var embedErr error
		vectors, embedErr = s.embedder.Embed(infermeta.With(embedCtx, infermeta.SemanticSearch), []string{text})
		return embedErr
	})
	if errors.Is(err, ErrBusy) {
		return "", ErrBusy
	}
	if embedCtx.Err() != nil {
		return "", embedCtx.Err()
	}
	if err != nil || len(vectors) != 1 {
		return "", errors.New("search embedding unavailable")
	}
	vector, err := vectorLiteral(vectors[0])
	if err != nil {
		return "", errors.New("invalid search embedding")
	}

	_, err = s.db.ExecContext(ctx, `INSERT INTO search_embedding_cache(workspace,project_id,profile,query_hash,embedding)
 VALUES($1,$2,$3,$4,$5::public.vector)
 ON CONFLICT(workspace,project_id,profile,query_hash) DO UPDATE
 SET embedding=excluded.embedding,created_at=excluded.created_at`, workspace, project, profile, hash[:], vector)
	if err != nil {
		return "", errStorage
	}
	return vector, nil
}
