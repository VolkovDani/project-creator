package testcaseassistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type SQLBasisReader struct {
	db *sql.DB
}

func NewSQLBasisReader(db *sql.DB) *SQLBasisReader {
	return &SQLBasisReader{db: db}
}

func (r *SQLBasisReader) Load(ctx context.Context, request Request) (Basis, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Basis{}, err
	}
	defer tx.Rollback()
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE workspace=$1 AND id=$2)`,
		request.Workspace, request.ProjectID).Scan(&allowed); err != nil {
		return Basis{}, err
	}
	if !allowed {
		return Basis{}, ErrUnavailable
	}
	var basis Basis
	var linked []string
	query := request.Behavior
	if request.Mode == ReviewMode {
		linked, query, err = loadCaseBasis(ctx, tx, request, &basis)
		if err != nil {
			return Basis{}, err
		}
	}
	if request.RequirementID != "" {
		var selectedText string
		basis.Selected, selectedText, err = loadSelected(ctx, tx, request)
		if err != nil {
			return Basis{}, err
		}
		linked = append(linked, request.RequirementID)
		query = selectedText + " " + query
	}
	if err := loadSources(ctx, tx, request, linked, keywords(query), &basis); err != nil {
		return Basis{}, err
	}
	return basis, tx.Commit()
}

func loadCaseBasis(ctx context.Context, tx *sql.Tx, request Request, basis *Basis) ([]string, string, error) {
	var summary CaseContext
	var stepsRaw, criteriaRaw []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,title,product_role,initial_state,preconditions,steps,pass_criteria FROM test_cases
		WHERE workspace=$1 AND project_id=$2 AND id=$3`, request.Workspace, request.ProjectID, request.CaseID).
		Scan(&summary.Revision, &summary.Title, &summary.Role, &summary.State, &summary.Preconditions, &stepsRaw, &criteriaRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrUnavailable
	}
	if err != nil {
		return nil, "", err
	}
	var steps []struct {
		ID, Action, ExpectedOutcome string
		Evidence                    []struct{ RequirementID string }
	}
	var criteria []struct{ ID, Text string }
	if json.Unmarshal(stepsRaw, &steps) != nil || json.Unmarshal(criteriaRaw, &criteria) != nil {
		return nil, "", ErrUnavailable
	}
	basis.Case = &summary
	basis.Fields = make(map[string]string, 2*len(steps)+len(criteria))
	parts := []string{summary.Title, summary.Role, summary.State, summary.Preconditions}
	var linked []string
	for _, step := range steps {
		basis.Fields["action:"+step.ID] = step.Action
		basis.Fields["expectation:"+step.ID] = step.ExpectedOutcome
		parts = append(parts, step.Action, step.ExpectedOutcome)
		for _, evidence := range step.Evidence {
			linked = append(linked, evidence.RequirementID)
		}
	}
	for _, criterion := range criteria {
		basis.Fields["criterion:"+criterion.ID] = criterion.Text
		parts = append(parts, criterion.Text)
	}
	rows, err := tx.QueryContext(ctx, `SELECT requirement_id FROM test_case_coverage
		WHERE workspace=$1 AND project_id=$2 AND case_id=$3 ORDER BY requirement_id`,
		request.Workspace, request.ProjectID, request.CaseID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, "", err
		}
		linked = append(linked, id)
	}
	return linked, strings.Join(parts, " "), rows.Err()
}

func loadSelected(ctx context.Context, tx *sql.Tx, request Request) (*SourceRevision, string, error) {
	selected := &SourceRevision{RequirementID: request.RequirementID}
	var effectiveText string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(e.version, r.version), coalesce(v.text,'') FROM active_requirements r
		LEFT JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		LEFT JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=e.version
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3`,
		request.Workspace, request.ProjectID, request.RequirementID).Scan(&selected.Version, &effectiveText)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrUnavailable
	}
	return selected, effectiveText, err
}

func keywords(text string) string {
	const maxTerms = 60
	terms := make([]string, 0, maxTerms)
	seen := map[string]bool{}
	for _, token := range strings.FieldsFunc(strings.ToLower(text), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) }) {
		if len(terms) >= maxTerms {
			break
		}
		if utf8.RuneCountInString(token) >= 3 && !seen[token] {
			seen[token] = true
			terms = append(terms, token)
		}
	}
	return strings.Join(terms, " | ")
}

func loadSources(ctx context.Context, tx *sql.Tx, request Request, linked []string, query string, basis *Basis) error {
	if linked == nil {
		linked = []string{}
	}
	const candidateLimit = 12
	rows, err := tx.QueryContext(ctx, `WITH candidates AS (
		SELECT r.id,v.version,CASE WHEN e.version IS NOT NULL THEN v.text END AS effective_text,
			e.activation_revision,
			r.id=ANY($3::text[]) AS linked,
			ts_rank(to_tsvector('simple',v.text),to_tsquery('simple',$4)) AS relevance
		FROM active_requirements r
		LEFT JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=coalesce(e.version,r.version)
		JOIN LATERAL (
			SELECT semantic_type,representation_type FROM requirement_classifications
			WHERE workspace=r.workspace AND project_id=r.project_id AND requirement_id=r.id AND text_version=v.version
				AND status='confirmed' AND (e.classification_revision IS NULL OR revision=e.classification_revision)
			ORDER BY revision DESC LIMIT 1
		) c ON true
		WHERE r.workspace=$1 AND r.project_id=$2 AND (c.semantic_type IN ('business_requirement','business_rule','functional_requirement')
			OR c.representation_type='acceptance_criterion')
	)
	SELECT id,version,effective_text,activation_revision FROM candidates
	WHERE linked OR relevance > 0
	ORDER BY id=$5 DESC, linked DESC, relevance DESC, id LIMIT $6`,
		request.Workspace, request.ProjectID, linked, query, request.RequirementID, candidateLimit)
	if err != nil {
		return err
	}
	defer rows.Close()
	basis.EffectiveEpochs = make(map[string]int)
	for rows.Next() {
		var source Snapshot
		var text *string
		var activation *int
		if err := rows.Scan(&source.RequirementID, &source.Version, &text, &activation); err != nil {
			return err
		}
		if activation != nil && text != nil {
			basis.EffectiveEpochs[source.RequirementID] = *activation
			source.Text = *text
			basis.Sources = append(basis.Sources, source)
		} else {
			basis.Unresolved = append(basis.Unresolved, SourceRevision{source.RequirementID, source.Version})
		}
	}
	return rows.Err()
}
