package testcaseimpact

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type SQLScanReader struct {
	db *sql.DB
}

func NewSQLScanReader(db *sql.DB) *SQLScanReader { return &SQLScanReader{db: db} }

func (r *SQLScanReader) Load(ctx context.Context, scope Scope, requirementID string) (ScanBasis, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ScanBasis{}, err
	}
	defer tx.Rollback()
	basis := ScanBasis{Activation: Activation{RequirementID: requirementID}}
	err = tx.QueryRowContext(ctx, `SELECT h.previous_version, e.version, e.activation_revision, old.text, current.text
		FROM active_requirements r JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		JOIN requirement_effective_revision_history h ON h.workspace=e.workspace AND h.project_id=e.project_id
			AND h.requirement_id=e.requirement_id AND h.activation_revision=e.activation_revision
		JOIN requirement_text_revisions old ON old.requirement_id=r.id AND old.version=h.previous_version
		JOIN requirement_text_revisions current ON current.requirement_id=r.id AND current.version=e.version
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3 AND h.previous_version<>e.version`,
		scope.Workspace, scope.ProjectID, requirementID).Scan(&basis.Activation.PreviousVersion, &basis.Activation.EffectiveVersion,
		&basis.Activation.Revision, &basis.Previous, &basis.Effective)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanBasis{}, ErrUnavailable
	}
	if err != nil {
		return ScanBasis{}, err
	}
	const maxCases = 100
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.title,c.product_role,c.initial_state,c.preconditions,c.revision,c.steps,c.pass_criteria,
		EXISTS(SELECT 1 FROM test_case_coverage link WHERE link.workspace=c.workspace AND link.project_id=c.project_id
			AND link.case_id=c.id AND link.requirement_id=$3) AS linked
		FROM test_cases c WHERE c.workspace=$1 AND c.project_id=$2
		ORDER BY linked DESC,c.id LIMIT $4`, scope.Workspace, scope.ProjectID, requirementID, maxCases+1)
	if err != nil {
		return ScanBasis{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(basis.Cases) == maxCases {
			basis.Incomplete = true
			break
		}
		c, err := readScanCase(rows)
		if err != nil {
			return ScanBasis{}, err
		}
		basis.Cases = append(basis.Cases, c)
	}
	if err = rows.Err(); err != nil {
		return ScanBasis{}, err
	}
	rows.Close()
	return basis, tx.Commit()
}

func readScanCase(rows *sql.Rows) (ScanCase, error) {
	var c ScanCase
	var stepsRaw, criteriaRaw []byte
	if err := rows.Scan(&c.ID, &c.Title, &c.Role, &c.State, &c.Preconditions, &c.Revision, &stepsRaw, &criteriaRaw, &c.Linked); err != nil {
		return ScanCase{}, err
	}
	var steps []struct{ ID, Action, ExpectedOutcome string }
	var criteria []struct{ ID, Text string }
	if json.Unmarshal(stepsRaw, &steps) != nil || json.Unmarshal(criteriaRaw, &criteria) != nil {
		return ScanCase{}, ErrUnavailable
	}
	c.Fields = make(map[string]string, 2*len(steps)+len(criteria))
	for _, step := range steps {
		c.Fields["action:"+step.ID] = step.Action
		c.Fields["expectation:"+step.ID] = step.ExpectedOutcome
	}
	for _, criterion := range criteria {
		c.Fields["criterion:"+criterion.ID] = criterion.Text
	}
	return c, nil
}
