package processgraphcache

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/VolkovDani/project-creator/internal/processgraph"
)

// Synchronous calls have no run ID or progress, and must not affect Latest.
func (s *Store) LoadDraft(ctx context.Context, target processgraph.Target, key string) (processgraph.Draft, bool, error) {
	var draft processgraph.Draft
	var data []byte
	err := s.db.QueryRowContext(ctx, `
  SELECT draft FROM sync_process_graph_cache
  WHERE workspace=$1 AND project_id=$2 AND profile=$3 AND snapshot_key=$4
    AND ($5::interval IS NULL OR created_at>statement_timestamp()-$5::interval)`,
		target.Workspace, target.Project, s.profile, key, s.ttl).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return draft, false, nil
	}
	if err != nil {
		return draft, false, err
	}
	if json.Unmarshal(data, &draft) != nil || len(draft.Edges) == 0 {
		return processgraph.Draft{}, false, nil
	}
	return draft, true, nil
}

func (s *Store) SaveDraft(ctx context.Context, target processgraph.Target, key string, draft processgraph.Draft) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
  INSERT INTO sync_process_graph_cache(workspace,project_id,profile,snapshot_key,draft)
  VALUES($1,$2,$3,$4,$5)
  ON CONFLICT(workspace,project_id,profile,snapshot_key) DO UPDATE
  SET draft=excluded.draft,created_at=excluded.created_at`, target.Workspace, target.Project, s.profile, key, data)
	return err
}
