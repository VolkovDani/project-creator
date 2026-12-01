package testcase

import (
	"context"
	"database/sql"
	"errors"

	"github.com/VolkovDani/project-creator/internal/project"
)

type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const coverageKind = "c.semantic_type = 'business_requirement'"
const evidenceKind = "(c.semantic_type IN ('business_requirement','business_rule','functional_requirement') OR c.representation_type = 'acceptance_criterion')"

func ProjectExists(ctx context.Context, db reader, scope Scope) (bool, error) {
	var exists bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM projects WHERE workspace=$1 AND id=$2)`,
		scope.Workspace, scope.Project).Scan(&exists)
	return exists, err
}

func GetSource(ctx context.Context, db reader, scope Scope, id string, version *int32) (*Source, error) {
	var source Source
	var current, effective Revision
	var currentVersion, effectiveVersion *int32
	var currentText, effectiveText *string
	err := db.QueryRowContext(ctx, `
		SELECT r.id,r.version,r.archived_at IS NOT NULL,coalesce(e.activation_revision,0),
			v.version,v.text,classification.revision,classification.semantic_type,classification.representation_type,
			ev.version,ev.text,ec.revision,ec.semantic_type,ec.representation_type
		FROM requirements r
		LEFT JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		LEFT JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=coalesce($4,r.version)
		LEFT JOIN LATERAL (
			SELECT c.revision,c.semantic_type,c.representation_type FROM requirement_classifications c
			WHERE c.workspace=r.workspace AND c.project_id=r.project_id AND c.requirement_id=r.id AND c.text_version=v.version
			  AND c.status='confirmed' AND (e.version IS DISTINCT FROM v.version OR c.revision=e.classification_revision)
			ORDER BY c.revision DESC LIMIT 1
		) classification ON true
		LEFT JOIN requirement_text_revisions ev ON ev.requirement_id=r.id AND ev.version=e.version
		LEFT JOIN requirement_classifications ec ON ec.workspace=r.workspace AND ec.project_id=r.project_id AND ec.requirement_id=r.id
			AND ec.revision=e.classification_revision AND ec.text_version=e.version AND ec.status='confirmed'
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3`,
		scope.Workspace, scope.Project, id, version).Scan(
		&source.RequirementID, &source.CurrentVersion, &source.Archived, &source.ActivationRevision,
		&currentVersion, &currentText, &current.ClassificationRevision, &current.SemanticType, &current.RepresentationType,
		&effectiveVersion, &effectiveText, &effective.ClassificationRevision, &effective.SemanticType, &effective.RepresentationType,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if currentVersion != nil {
		current.Version, current.Text = *currentVersion, *currentText
		source.Revision = &current
	}
	if effectiveVersion != nil && effective.ClassificationRevision != nil {
		effective.Version, effective.Text = *effectiveVersion, *effectiveText
		source.Effective = &effective
	}
	return &source, nil
}

func ListSources(ctx context.Context, db *sql.DB, scope Scope, purpose Purpose, after string, limit int) ([]SourceItem, error) {
	kind := evidenceKind
	if purpose == CoverageSource {
		kind = coverageKind
	}
	rows, err := db.QueryContext(ctx, `
		SELECT r.id,v.version,v.text,c.revision,c.semantic_type,c.representation_type
		FROM active_requirements r
		LEFT JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=coalesce(e.version,r.version)
		JOIN LATERAL (
			SELECT c.revision,c.semantic_type,c.representation_type FROM requirement_classifications c
			WHERE c.workspace=r.workspace AND c.project_id=r.project_id AND c.requirement_id=r.id AND c.text_version=v.version
			  AND c.status='confirmed' AND (e.classification_revision IS NULL OR c.revision=e.classification_revision)
			ORDER BY c.revision DESC LIMIT 1
		) c ON true
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id>$3 AND `+kind+`
		ORDER BY r.id LIMIT $4`, scope.Workspace, scope.Project, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []SourceItem
	for rows.Next() {
		var item SourceItem
		v := &item.Revision
		if err = rows.Scan(&item.RequirementID, &v.Version, &v.Text, &v.ClassificationRevision, &v.SemanticType, &v.RepresentationType); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type Activation struct {
	RequirementID                   string
	Version, ClassificationRevision int32
	ExpectedClassificationRevision  int32
	ExpectedActivationRevision      int32
}

func SetEffective(ctx context.Context, db *sql.DB, scope Scope, activation Activation) (*Source, []project.FieldError, error) {
	// Verify the exact original and decision even when a newer draft exists.
	const eligible = `
		SELECT r.workspace,r.project_id,r.id,v.version,c.revision
		FROM active_requirements r
		JOIN requirement_text_revisions v ON v.requirement_id=r.id AND v.version=$4
		JOIN requirement_classifications c ON c.workspace=r.workspace AND c.project_id=r.project_id AND c.requirement_id=r.id
			AND c.text_version=v.version AND c.revision=$5 AND c.status='confirmed'
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3 AND ` + evidenceKind
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	args := []any{scope.Workspace, scope.Project, activation.RequirementID, activation.Version, activation.ClassificationRevision}
	var version int32
	err = tx.QueryRowContext(ctx, "SELECT version FROM ("+eligible+") eligible", args...).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, []project.FieldError{invalidSource("classificationRevision")}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var previousVersion, previousClassificationRevision *int32
	var epoch int32
	err = tx.QueryRowContext(ctx, `
		SELECT version,classification_revision,activation_revision FROM requirement_effective_revisions
		WHERE workspace=$1 AND project_id=$2 AND requirement_id=$3 FOR UPDATE`, args[:3]...).
		Scan(&previousVersion, &previousClassificationRevision, &epoch)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	if epoch != activation.ExpectedActivationRevision {
		return nil, conflict("expectedActivationRevision"), nil
	}
	expected := activation.ExpectedClassificationRevision
	if previousClassificationRevision == nil && expected != 0 ||
		previousClassificationRevision != nil && *previousClassificationRevision != expected {
		return nil, conflict("expectedClassificationRevision"), nil
	}
	if previousClassificationRevision == nil || *previousClassificationRevision != activation.ClassificationRevision {
		nextEpoch := epoch + 1
		var result sql.Result
		if epoch == 0 {
			result, err = tx.ExecContext(ctx, `
				WITH eligible(workspace,project_id,requirement_id,version,classification_revision) AS (`+eligible+`)
				INSERT INTO requirement_effective_revisions(workspace,project_id,requirement_id,version,classification_revision,activation_revision)
				SELECT workspace,project_id,requirement_id,version,classification_revision,$6 FROM eligible
				ON CONFLICT(requirement_id) DO NOTHING`, append(args, nextEpoch)...)
		} else {
			result, err = tx.ExecContext(ctx, `
				WITH eligible(workspace,project_id,requirement_id,version,classification_revision) AS (`+eligible+`)
				UPDATE requirement_effective_revisions e SET version=v.version,classification_revision=v.classification_revision,activation_revision=$6
				FROM eligible v WHERE e.workspace=v.workspace AND e.project_id=v.project_id AND e.requirement_id=v.requirement_id`, append(args, nextEpoch)...)
		}
		if err != nil {
			return nil, nil, err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return nil, nil, err
		}
		if changed != 1 {
			return nil, conflict("expectedActivationRevision"), nil
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO requirement_effective_revision_history(workspace,project_id,requirement_id,version,classification_revision,activation_revision,previous_version,previous_classification_revision)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, append(args, nextEpoch, previousVersion, previousClassificationRevision)...)
		if err != nil {
			return nil, nil, err
		}
	}
	source, err := GetSource(ctx, tx, scope, activation.RequirementID, &activation.Version)
	if err != nil {
		return nil, nil, err
	}
	return source, nil, tx.Commit()
}
