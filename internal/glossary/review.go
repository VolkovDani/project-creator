package glossary

import (
	"context"
	"database/sql"
	"errors"
	"slices"
)

type FormDecision struct {
	FindingID, TermID, Action string
	TermVersion               int
	Position
}

func readDecisions(ctx context.Context, db Reader, w, p string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT decision_key,status FROM glossary_form_decisions WHERE workspace=$1 AND project_id=$2`, w, p)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	decisions := map[string]string{}
	for rows.Next() {
		var key, status string
		if err := rows.Scan(&key, &status); err != nil {
			return nil, err
		}
		decisions[key] = status
	}
	return decisions, rows.Err()
}

// ReviewForm recomputes the permitted action from current evidence. No
// client-provided label, rule or source text becomes a glossary fact.
func ReviewForm(ctx context.Context, db *sql.DB, w, p string, d FormDecision) (bool, error) {
	if d.FindingID == "" || d.TermID == "" || d.TermVersion < 1 || !slices.Contains([]string{"accept", "exclude", "reset"}, d.Action) {
		return false, nil
	}
	tx, err := lockProjectChange(ctx, db, w, p)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	fs, err := Findings(ctx, tx, w, p, FindingFilter{ID: d.FindingID, TermID: d.TermID, exact: d.Position, Limit: 1})
	if err != nil || len(fs) != 1 {
		return false, err
	}
	f := fs[0]
	if f.TermVersion != d.TermVersion {
		return false, nil
	}
	if (f.Rule == "ambiguous") != (d.SourceID != "") {
		return false, nil
	}
	key := f.decisionKey(d.Position)
	if d.Action == "reset" {
		if f.Status != "accepted" && f.Status != "excluded" {
			return false, nil
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM glossary_form_decisions WHERE workspace=$1 AND project_id=$2 AND term_id=$3 AND decision_key=$4`, w, p, f.TermID, key)
	} else {
		if f.Status != "review" && f.Status != "automatic" {
			return false, nil
		}
		status := "excluded"
		if d.Action == "accept" {
			status = "accepted"
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO glossary_form_decisions
  (workspace,project_id,term_id,decision_key,status,source_id,source_version,span_start,span_end)
  VALUES($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,0),CASE WHEN $6<>'' THEN $8::integer END,CASE WHEN $6<>'' THEN $9::integer END)`,
			w, p, f.TermID, key, status, d.SourceID, d.SourceVersion, d.Start, d.End)
	}
	if err != nil {
		return false, err
	}
	if err = emitGlossaryChange(ctx, tx, w, []string{"project:" + p + ":glossary"}); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
