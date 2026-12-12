package glossary

import (
	"context"
	"database/sql"
	"encoding/json"
)

type formSource struct {
	ID      string      `json:"id"`
	Version int         `json:"version"`
	Matches []FormMatch `json:"matches"`
}

// IndexRequirement runs after a requirement insert or text update, while the
// transaction still holds the same advisory lock as a glossary edit.
func IndexRequirement(ctx context.Context, tx *sql.Tx, workspace, projectID, id string, version int, text string) error {
	terms, err := List(ctx, tx, workspace, projectID)
	if err != nil {
		return err
	}
	if len(terms) == 0 {
		return nil // Removing the last term clears the project index.
	}
	return writeFormSources(ctx, tx, workspace, projectID, []formSource{{id, version, FindForms(terms)(text)}})
}

// Rebuild archived sources too so that a restore does not revive outdated
// forms. Read in key order and keep only a batch of matches, not source texts.
func rebuildFormSources(ctx context.Context, tx *sql.Tx, workspace, projectID string, terms []Term) error {
	if len(terms) == 0 {
		_, err := tx.ExecContext(ctx, `DELETE FROM glossary_form_sources WHERE workspace=$1 AND project_id=$2`, workspace, projectID)
		return err
	}
	find := FindForms(terms)
	const batchSize = 64
	after := ""
	for {
		rows, err := tx.QueryContext(ctx, `
			SELECT id,version,text FROM requirements
			WHERE workspace=$1 AND project_id=$2 AND id>$3 ORDER BY id LIMIT $4`, workspace, projectID, after, batchSize)
		if err != nil {
			return err
		}
		var batch []formSource
		for rows.Next() {
			var s formSource
			var text string
			if err = rows.Scan(&s.ID, &s.Version, &text); err != nil {
				rows.Close()
				return err
			}
			s.Matches = find(text)
			batch = append(batch, s)
			after = s.ID
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if len(batch) > 0 {
			if err = writeFormSources(ctx, tx, workspace, projectID, batch); err != nil {
				return err
			}
		}
		if len(batch) < batchSize {
			return nil
		}
	}
}

func writeFormSources(ctx context.Context, tx *sql.Tx, workspace, projectID string, batch []formSource) error {
	for i := range batch {
		if batch[i].Matches == nil {
			batch[i].Matches = []FormMatch{}
		}
	}
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO glossary_form_sources AS f(workspace,project_id,source_id,source_version,matches)
		SELECT r.workspace,r.project_id,r.id,r.version,s.matches
		FROM jsonb_to_recordset($3::jsonb) AS s(id text,version integer,matches jsonb)
		JOIN requirements r ON r.id=s.id AND r.version=s.version
		WHERE r.workspace=$1 AND r.project_id=$2
		ON CONFLICT(source_id) DO UPDATE SET source_version=excluded.source_version,matches=excluded.matches
		WHERE (f.source_version,f.matches) IS DISTINCT FROM (excluded.source_version,excluded.matches)`,
		workspace, projectID, data)
	return err
}
