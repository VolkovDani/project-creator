package testcase

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/project"
)

func List(ctx context.Context, db *sql.DB, scope Scope, requirement *string, after string, limit int) ([]Item, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT t.id,t.title,t.revision FROM test_cases t
		WHERE t.workspace=$1 AND t.project_id=$2 AND t.id>$3 AND (
			$4::text IS NULL OR EXISTS(
				SELECT FROM test_case_coverage c WHERE c.workspace=t.workspace AND c.project_id=t.project_id
					AND c.case_id=t.id AND c.requirement_id=$4
			)
		)
		ORDER BY t.id LIMIT $5`, scope.Workspace, scope.Project, after, requirement, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var item Item
		if err = rows.Scan(&item.ID, &item.Title, &item.Revision); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func Get(ctx context.Context, db *sql.DB, scope Scope, id string) (*Case, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	item, err := load(ctx, tx, scope, id, false)
	if err != nil {
		return nil, err
	}
	return item, tx.Commit()
}

func load(ctx context.Context, tx *sql.Tx, scope Scope, id string, lock bool) (*Case, error) {
	item := Case{ID: id}
	var steps, criteria []byte
	query := `
		SELECT revision,title,product_role,initial_state,preconditions,steps,pass_criteria FROM test_cases
		WHERE workspace=$1 AND project_id=$2 AND id=$3`
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRowContext(ctx, query, scope.Workspace, scope.Project, id).Scan(
		&item.Revision, &item.Title, &item.ProductRole, &item.InitialState, &item.Preconditions, &steps, &criteria,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(steps, &item.Steps); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(criteria, &item.PassCriteria); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT requirement_id,version,start_offset,end_offset FROM test_case_coverage
		WHERE workspace=$1 AND project_id=$2 AND case_id=$3 ORDER BY requirement_id`, scope.Workspace, scope.Project, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref Coverage
		if err = rows.Scan(&ref.RequirementID, &ref.Version, &ref.Start, &ref.End); err != nil {
			return nil, err
		}
		item.Coverage = append(item.Coverage, ref)
	}
	return &item, rows.Err()
}

func Save(ctx context.Context, db *sql.DB, scope Scope, item Case) (*Case, []project.FieldError, error) {
	if errs := validate(&item); len(errs) > 0 {
		return nil, errs, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	var original *Case
	create := item.ID == ""
	if create {
		exists, err := ProjectExists(ctx, tx, scope)
		if err != nil {
			return nil, nil, err
		}
		if !exists {
			return nil, conflict("projectId"), nil
		}
	} else {
		original, err = load(ctx, tx, scope, item.ID, true)
		if err != nil {
			return nil, nil, err
		}
		if original == nil || original.Revision != item.Revision {
			return nil, conflict("revision"), nil
		}
	}
	errs, err := validateReferences(ctx, tx, scope, item, original)
	if err != nil || len(errs) > 0 {
		return nil, errs, err
	}
	steps, err := json.Marshal(item.Steps)
	if err != nil {
		return nil, nil, err
	}
	criteria, err := json.Marshal(item.PassCriteria)
	if err != nil {
		return nil, nil, err
	}
	if create {
		id := make([]byte, 16)
		if _, err = rand.Read(id); err != nil {
			return nil, nil, err
		}
		item.ID = hex.EncodeToString(id)
		item.Revision = 1
		_, err = tx.ExecContext(ctx, `
			INSERT INTO test_cases(workspace,project_id,id,revision,title,product_role,initial_state,preconditions,steps,pass_criteria)
			VALUES($1,$2,$3,1,$4,$5,$6,$7,$8,$9)`, scope.Workspace, scope.Project, item.ID,
			item.Title, item.ProductRole, item.InitialState, item.Preconditions, steps, criteria)
	} else {
		item.Revision++
		_, err = tx.ExecContext(ctx, `
			UPDATE test_cases SET revision=$4,title=$5,product_role=$6,initial_state=$7,preconditions=$8,steps=$9,pass_criteria=$10
			WHERE workspace=$1 AND project_id=$2 AND id=$3`, scope.Workspace, scope.Project, item.ID, item.Revision,
			item.Title, item.ProductRole, item.InitialState, item.Preconditions, steps, criteria)
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM test_case_coverage WHERE workspace=$1 AND project_id=$2 AND case_id=$3`,
		scope.Workspace, scope.Project, item.ID); err != nil {
		return nil, nil, err
	}
	for _, ref := range item.Coverage {
		if err = writeCoverage(ctx, tx, scope, item.ID, ref); err != nil {
			return nil, nil, err
		}
	}
	return &item, nil, tx.Commit()
}

func Attach(ctx context.Context, db *sql.DB, scope Scope, id string, revision int32, ref Coverage) (*Case, []project.FieldError, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	item, err := load(ctx, tx, scope, id, true)
	if err != nil {
		return nil, nil, err
	}
	if item == nil || item.Revision != revision {
		return nil, conflict("revision"), nil
	}
	i := slices.IndexFunc(item.Coverage, func(existing Coverage) bool { return existing.RequirementID == ref.RequirementID })
	if i >= 0 && sameCoverage(item.Coverage[i], ref) {
		return item, nil, tx.Commit()
	}
	if max := rules.Limits["coverage"]; i < 0 && len(item.Coverage) >= max {
		e := fieldError("MAX_ITEMS", "testCases.maxItems", "coverage")
		e.Params = map[string]int{"max": max}
		return nil, []project.FieldError{e}, nil
	}
	if errs, err := validateCoverage(ctx, tx, scope, ref, []string{"coverage"}); len(errs) > 0 || err != nil {
		return nil, errs, err
	}
	item.Revision++
	if _, err = tx.ExecContext(ctx, `UPDATE test_cases SET revision=$4 WHERE workspace=$1 AND project_id=$2 AND id=$3`,
		scope.Workspace, scope.Project, id, item.Revision); err != nil {
		return nil, nil, err
	}
	if err = writeCoverage(ctx, tx, scope, id, ref); err != nil {
		return nil, nil, err
	}
	if i < 0 {
		item.Coverage = append(item.Coverage, ref)
	} else {
		item.Coverage[i] = ref
	}
	return item, nil, tx.Commit()
}

func writeCoverage(ctx context.Context, tx *sql.Tx, scope Scope, id string, ref Coverage) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO test_case_coverage(workspace,project_id,case_id,requirement_id,version,start_offset,end_offset)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(workspace,project_id,case_id,requirement_id)
		DO UPDATE SET version=excluded.version,start_offset=excluded.start_offset,end_offset=excluded.end_offset`,
		scope.Workspace, scope.Project, id, ref.RequirementID, ref.Version, ref.Start, ref.End)
	return err
}

func validateReferences(ctx context.Context, tx *sql.Tx, scope Scope, item Case, old *Case) ([]project.FieldError, error) {
	var errs []project.FieldError
	previousSteps := make(map[string][]Evidence)
	previousCoverage := make(map[string]Coverage)
	if old != nil {
		for _, step := range old.Steps {
			previousSteps[step.ID] = step.Evidence
		}
		for _, ref := range old.Coverage {
			previousCoverage[ref.RequirementID] = ref
		}
	}
	for i, ref := range item.Coverage {
		if sameCoverage(previousCoverage[ref.RequirementID], ref) && ref.RequirementID != "" {
			continue
		}
		validation, err := validateCoverage(ctx, tx, scope, ref, []string{"coverage", strconv.Itoa(i)})
		if err != nil {
			return nil, err
		}
		errs = append(errs, validation...)
	}
	for i, step := range item.Steps {
		for j, ref := range step.Evidence {
			if slices.Contains(previousSteps[step.ID], ref) {
				continue
			}
			path := []string{"steps", strconv.Itoa(i), "evidence", strconv.Itoa(j)}
			source, err := GetSource(ctx, tx, scope, ref.RequirementID, &ref.Version)
			if err != nil {
				return nil, err
			}
			if source == nil || source.Archived || !eligibleEvidence(source.Revision) {
				errs = append(errs, invalidSource(path...))
			} else if !validRange(source.Revision.Text, ref.Start, ref.End) {
				errs = append(errs, invalidRange(path...))
			}
		}
	}
	return errs, nil
}

func validateCoverage(ctx context.Context, db reader, scope Scope, ref Coverage, path []string) ([]project.FieldError, error) {
	if (ref.Version == nil) != (ref.Start == nil) || (ref.Version == nil) != (ref.End == nil) {
		return []project.FieldError{invalidRange(path...)}, nil
	}
	source, err := GetSource(ctx, db, scope, ref.RequirementID, ref.Version)
	if err != nil {
		return nil, err
	}
	if source == nil || source.Archived {
		return []project.FieldError{invalidSource(path...)}, nil
	}
	revision := source.Revision
	if ref.Version == nil && source.Effective != nil {
		revision = source.Effective
	}
	if revision == nil || revision.SemanticType == nil || *revision.SemanticType != "business_requirement" {
		return []project.FieldError{invalidSource(path...)}, nil
	}
	if ref.Start != nil && !validRange(revision.Text, *ref.Start, *ref.End) {
		return []project.FieldError{invalidRange(path...)}, nil
	}
	return nil, nil
}

func validRange(text string, start, end int32) bool {
	return start >= 0 && end > start && int(end) <= utf8.RuneCountInString(text)
}

func eligibleEvidence(revision *Revision) bool {
	if revision == nil || revision.SemanticType == nil || revision.RepresentationType == nil {
		return false
	}
	switch *revision.SemanticType {
	case "business_requirement", "business_rule", "functional_requirement":
		return true
	default:
		return *revision.RepresentationType == "acceptance_criterion"
	}
}
