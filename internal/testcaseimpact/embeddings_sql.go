package testcaseimpact

import (
	"context"
	"database/sql"
	"encoding/binary"
	"math"
	"time"

	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/jackc/pgx/v5/pgtype"
)

type sqlEmbeddingCache struct {
	db  *sql.DB
	ttl pgtype.Interval
}

func embeddingCacheInterval(ttl time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: ttl.Microseconds(), Valid: ttl > 0}
}

func (c *sqlEmbeddingCache) read(ctx context.Context, scope Scope, profile string, keys []string) (map[string][]float32, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := c.db.QueryContext(ctx, `
		SELECT text_hash,embedding
		FROM test_case_impact_embeddings
		WHERE workspace=$1 AND project_id=$2 AND profile=$3 AND text_hash=ANY($4::text[])
		  AND ($5::interval IS NULL OR created_at>statement_timestamp()-$5::interval)
	`, scope.Workspace, scope.ProjectID, profile, keys, c.ttl)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	vectors := make(map[string][]float32)
	for rows.Next() {
		var key string
		var encoded []byte
		if err := rows.Scan(&key, &encoded); err != nil {
			return nil, err
		}
		if len(encoded) != rag.Dimensions*4 {
			continue
		}
		vector := make([]float32, rag.Dimensions)
		for i := range vector {
			vector[i] = math.Float32frombits(binary.LittleEndian.Uint32(encoded[i*4:]))
		}
		vectors[key] = vector
	}
	return vectors, rows.Err()
}

func (c *sqlEmbeddingCache) save(ctx context.Context, scope Scope, profile string, vectors map[string][]float32) error {
	keys := make([]string, 0, len(vectors))
	values := make([][]byte, 0, len(vectors))
	for key, vector := range vectors {
		encoded := make([]byte, len(vector)*4)
		for i, value := range vector {
			binary.LittleEndian.PutUint32(encoded[i*4:], math.Float32bits(value))
		}
		keys = append(keys, key)
		values = append(values, encoded)
	}
	_, err := c.db.ExecContext(ctx, `
		INSERT INTO test_case_impact_embeddings(workspace,project_id,profile,text_hash,embedding)
		SELECT $1,$2,$3,chunk_key,vector_bytes FROM unnest($4::text[],$5::bytea[]) AS row(chunk_key,vector_bytes)
		ON CONFLICT(workspace,project_id,profile,text_hash) DO UPDATE SET embedding=EXCLUDED.embedding,created_at=EXCLUDED.created_at
	`, scope.Workspace, scope.ProjectID, profile, keys, values)
	return err
}

func CountEmbeddings(ctx context.Context, db *sql.DB, projectID string) (int64, error) {
	var count int64
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM test_case_impact_embeddings WHERE $1='' OR project_id=$1`, projectID).Scan(&count)
	return count, err
}

func ClearEmbeddings(ctx context.Context, db *sql.DB, projectID string) (int64, error) {
	result, err := db.ExecContext(ctx, `DELETE FROM test_case_impact_embeddings WHERE $1='' OR project_id=$1`, projectID)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
