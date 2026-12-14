package graph

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/glossary"
	"github.com/VolkovDani/project-creator/internal/project"
	"github.com/VolkovDani/project-creator/internal/requirement"
	graphql "github.com/graph-gophers/graphql-go"
	"github.com/jackc/pgx/v5/pgconn"
)

func fieldErrors(in []project.FieldError) []*FieldError {
	out := make([]*FieldError, 0, len(in))
	for _, e := range in {
		p := []*ErrorParam{}
		for k, v := range e.Params {
			p = append(p, &ErrorParam{Key: k, Value: int32(v)})
		}
		out = append(out, &FieldError{Path: e.Path, Code: e.Code, MessageKey: e.MessageKey, Params: p})
	}
	return out
}

func validateRequirementIdentifier(input *string) (*string, []project.FieldError) {
	if input == nil {
		return nil, nil
	}
	value, errs := requirement.ValidateIdentifier(*input)
	if value == "" {
		return nil, errs
	}
	return &value, errs
}

func requirementWriteError(err error) (*RequirementPayload, error) {
	var dbError *pgconn.PgError
	if errors.As(err, &dbError) && dbError.Code == "23505" && dbError.ConstraintName == "requirement_project_identifier" {
		return &RequirementPayload{FieldErrors: []*FieldError{{Path: []string{"input", "identifier"}, Code: "DUPLICATE", MessageKey: "validation.requirementIdentifierTaken", Params: []*ErrorParam{}}}}, nil
	}
	return nil, errors.New("storage failure")
}

func (r *Resolver) RequirementIdentifiers(ctx context.Context, args RequirementIdentifiersArgs) ([]*RequirementIdentifier, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if len(args.Ids) < 1 || len(args.Ids) > 100 {
		return nil, errors.New("invalid requirement selection")
	}
	ids := make([]string, len(args.Ids))
	for i, id := range args.Ids {
		ids[i] = string(id)
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id,identifier FROM requirements WHERE workspace=$1 AND project_id=$2 AND id=ANY($3::text[]) ORDER BY id`, workspace(ctx), args.ProjectId, ids)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	defer rows.Close()
	result := []*RequirementIdentifier{}
	for rows.Next() {
		var label RequirementIdentifier
		if err := rows.Scan(&label.ID, &label.Identifier); err != nil {
			return nil, errors.New("storage failure")
		}
		result = append(result, &label)
	}
	if rows.Err() != nil {
		return nil, errors.New("storage failure")
	}
	if len(result) > 0 {
		addCacheDependency(ctx, "project:"+string(args.ProjectId)+":requirements")
	}
	return result, nil
}

func (r *Resolver) setSummaryVisibility(p *Requirement) {
	if r.Summaries != nil {
		p.HideSummary = r.Summaries.UsesShortSource(analysis.Source{ID: string(p.ID), Version: int(p.Version), Text: p.Text})
	}
}

func (r *Resolver) Requirements(ctx context.Context, args RequirementsArgs) ([]*Requirement, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if args.Limit < 1 || args.Limit > 100 || args.Offset < 0 {
		return nil, errors.New("invalid pagination")
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT id,project_id,text,version,created_at,updated_at,identifier FROM active_requirements WHERE workspace=$1 AND project_id=$2 ORDER BY created_at,id LIMIT $3 OFFSET $4`, workspace(ctx), args.ProjectId, args.Limit, args.Offset)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	defer rows.Close()
	out := []*Requirement{}
	for rows.Next() {
		p := &Requirement{}
		if err := rows.Scan(&p.ID, &p.ProjectId, &p.Text, &p.Version, &p.CreatedAt, &p.UpdatedAt, &p.Identifier); err != nil {
			return nil, errors.New("storage failure")
		}
		r.setSummaryVisibility(p)
		out = append(out, p)
	}
	if rows.Err() != nil {
		return nil, errors.New("storage failure")
	}
	return out, nil
}
func (r *Resolver) CreateRequirement(ctx context.Context, args CreateRequirementArgs) (*RequirementPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	value, validation := requirement.Validate(args.Input.Text)
	identifier, identifierErrors := validateRequirementIdentifier(args.Input.Identifier)
	validation = append(validation, identifierErrors...)
	payload := &RequirementPayload{FieldErrors: fieldErrors(validation)}
	if len(validation) > 0 {
		return payload, nil
	}
	var exists bool
	if err := r.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE workspace=$1 AND id=$2)`, workspace(ctx), args.Input.ProjectId).Scan(&exists); err != nil {
		return nil, errors.New("storage failure")
	}
	if !exists {
		return payload, nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	p := &Requirement{ID: graphql.ID(requirement.NewID()), ProjectId: args.Input.ProjectId, Text: value, Version: 1, CreatedAt: now, UpdatedAt: now, Identifier: identifier}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return requirementWriteError(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO requirements(id,workspace,project_id,text,version,created_at,updated_at,identifier) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, p.ID, workspace(ctx), p.ProjectId, p.Text, p.Version, now, now, identifier); err != nil {
		return requirementWriteError(err)
	}
	return r.commitRequirementText(ctx, tx, p, payload)
}

func (r *Resolver) UpdateRequirement(ctx context.Context, args UpdateRequirementArgs) (*RequirementPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	value, validation := requirement.Validate(args.Input.Text)
	validation = append(validation, requirement.ValidateChangeReason(args.Input.ChangeReason)...)
	identifier, identifierErrors := validateRequirementIdentifier(args.Input.Identifier)
	validation = append(validation, identifierErrors...)
	payload := &RequirementPayload{FieldErrors: fieldErrors(validation)}
	if len(validation) > 0 {
		return payload, nil
	}
	p := &Requirement{}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return requirementWriteError(err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `
		WITH edited AS (
			UPDATE requirements SET text=$1,version=version+1,updated_at=$2,
			    identifier=CASE WHEN $8 THEN $9 ELSE identifier END
			WHERE id=$3 AND project_id=$4 AND workspace=$5 AND version=$6 AND archived_at IS NULL
			  AND (NOT $8 OR identifier IS NOT DISTINCT FROM $10)
			RETURNING id,project_id,text,version,created_at,updated_at,identifier
		), saved AS (
			INSERT INTO requirement_text_revisions(requirement_id,version,text,change_reason,created_at)
			SELECT id,version,text,$7,updated_at FROM edited
			RETURNING requirement_id
		)
		SELECT id,project_id,text,version,created_at,updated_at,identifier
		FROM edited JOIN saved ON saved.requirement_id=edited.id`, value, now, args.Input.ID, args.Input.ProjectId, workspace(ctx), args.Input.Version, args.Input.ChangeReason, args.Input.Identifier != nil, identifier, args.Input.ExpectedIdentifier).Scan(&p.ID, &p.ProjectId, &p.Text, &p.Version, &p.CreatedAt, &p.UpdatedAt, &p.Identifier)
	if err == sql.ErrNoRows {
		payload.FieldErrors = append(payload.FieldErrors, &FieldError{Path: []string{"input", "text"}, Code: "CONFLICT", MessageKey: "validation.conflict", Params: []*ErrorParam{}})
		return payload, nil
	}
	if err != nil {
		return requirementWriteError(err)
	}
	return r.commitRequirementText(ctx, tx, p, payload)
}

func (r *Resolver) commitRequirementText(ctx context.Context, tx *sql.Tx, p *Requirement, payload *RequirementPayload) (*RequirementPayload, error) {
	if err := glossary.IndexRequirement(ctx, tx, workspace(ctx), string(p.ProjectId), string(p.ID), int(p.Version), p.Text); err != nil {
		return requirementWriteError(err)
	}
	if err := tx.Commit(); err != nil {
		return requirementWriteError(err)
	}
	addCacheDependency(ctx, "project:"+string(p.ProjectId)+":requirements")
	r.setSummaryVisibility(p)
	payload.Requirement = p
	return payload, nil
}

// SetRequirementIdentifier edits project metadata without advancing the source text version.
func (r *Resolver) SetRequirementIdentifier(ctx context.Context, args SetRequirementIdentifierArgs) (*RequirementPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	input := args.Input
	value, validation := validateRequirementIdentifier(&input.Identifier)
	payload := &RequirementPayload{FieldErrors: fieldErrors(validation)}
	if len(validation) > 0 {
		return payload, nil
	}
	p := &Requirement{}
	err := r.DB.QueryRowContext(ctx, `
		UPDATE requirements SET identifier=$1, updated_at=$2
		WHERE workspace=$3 AND project_id=$4 AND id=$5 AND version=$6 AND archived_at IS NULL
		  AND identifier IS NOT DISTINCT FROM $7
		RETURNING id,project_id,text,version,created_at,updated_at,identifier`,
		value, time.Now().UTC().Format(time.RFC3339Nano), workspace(ctx), input.ProjectId, input.ID, input.Version, input.ExpectedIdentifier).
		Scan(&p.ID, &p.ProjectId, &p.Text, &p.Version, &p.CreatedAt, &p.UpdatedAt, &p.Identifier)
	if errors.Is(err, sql.ErrNoRows) {
		payload.FieldErrors = append(payload.FieldErrors, &FieldError{Path: []string{"input", "identifier"}, Code: "CONFLICT", MessageKey: "validation.conflict", Params: []*ErrorParam{}})
		return payload, nil
	}
	if err != nil {
		return requirementWriteError(err)
	}
	addCacheDependency(ctx, "project:"+string(p.ProjectId)+":requirements")
	r.setSummaryVisibility(p)
	payload.Requirement = p
	return payload, nil
}

func (r *Resolver) ArchiveRequirement(ctx context.Context, args ArchiveRequirementArgs) (bool, error) {
	if err := consume(ctx); err != nil {
		return false, err
	}
	return r.changeArchivedRequirement(ctx, args.ProjectId, `UPDATE requirements SET archived_at=$5
		WHERE workspace=$1 AND project_id=$2 AND id=$3 AND version=$4 AND archived_at IS NULL`,
		workspace(ctx), args.ProjectId, args.ID, args.Version, time.Now().UTC().Format(time.RFC3339Nano))
}

func (r *Resolver) RestoreRequirement(ctx context.Context, args RestoreRequirementArgs) (bool, error) {
	if err := consume(ctx); err != nil {
		return false, err
	}
	return r.changeArchivedRequirement(ctx, args.ProjectId, `UPDATE requirements SET archived_at=NULL
		WHERE workspace=$1 AND project_id=$2 AND id=$3 AND version=$4 AND archived_at=$5`,
		workspace(ctx), args.ProjectId, args.ID, args.Version, args.ArchivedAt)
}

// Only successful scoped writes may contribute entity tags to the HTTP response.
func (r *Resolver) changeArchivedRequirement(ctx context.Context, projectID graphql.ID, statement string, values ...any) (bool, error) {
	result, err := r.DB.ExecContext(ctx, statement, values...)
	if err != nil {
		return false, errors.New("storage failure")
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, errors.New("storage failure")
	}
	if count != 1 {
		return false, nil
	}
	addCacheDependency(ctx, "projects")
	addCacheDependency(ctx, "project:"+string(projectID))
	addCacheDependency(ctx, "project:"+string(projectID)+":requirements")
	return true, nil
}

func (r *Resolver) DeleteRequirement(ctx context.Context, args DeleteRequirementArgs) (*DeleteRequirementPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if args.Confirmed == nil || !*args.Confirmed || args.ArchivedAt == nil {
		return &DeleteRequirementPayload{Deleted: false}, nil
	}
	deleted, err := r.changeArchivedRequirement(ctx, args.ProjectId, `DELETE FROM requirements WHERE id=$1 AND project_id=$2 AND workspace=$3 AND version=$4 AND archived_at=$5`, args.ID, args.ProjectId, workspace(ctx), args.Version, args.ArchivedAt)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	return &DeleteRequirementPayload{Deleted: deleted}, nil
}

func (r *Resolver) RequirementRevisionHistory(ctx context.Context, args RequirementRevisionHistoryArgs) ([]*RequirementTextRevision, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if args.First < 1 || args.First > 100 || (args.BeforeVersion != nil && *args.BeforeVersion < 1) {
		return nil, errors.New("invalid pagination")
	}
	rows, err := r.DB.QueryContext(ctx, `
		SELECT h.version,h.text,previous.text,h.change_reason,h.author,h.created_at
		FROM requirements r
		JOIN requirement_text_revisions h ON h.requirement_id=r.id
		LEFT JOIN requirement_text_revisions previous ON previous.requirement_id=h.requirement_id AND previous.version=h.version-1
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3
		  AND ($4::int IS NULL OR h.version < $4)
		ORDER BY h.version DESC LIMIT $5`, workspace(ctx), args.ProjectId, args.RequirementId, args.BeforeVersion, args.First)
	if err != nil {
		return nil, errors.New("storage failure")
	}
	defer rows.Close()
	result := []*RequirementTextRevision{}
	for rows.Next() {
		var revision RequirementTextRevision
		if err := rows.Scan(&revision.Version, &revision.Text, &revision.PreviousText, &revision.ChangeReason, &revision.Author, &revision.CreatedAt); err != nil {
			return nil, errors.New("storage failure")
		}
		result = append(result, &revision)
	}
	if rows.Err() != nil {
		return nil, errors.New("storage failure")
	}
	authorized := len(result) > 0
	if !authorized {
		err = r.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM requirements WHERE workspace=$1 AND project_id=$2 AND id=$3)`, workspace(ctx), args.ProjectId, args.RequirementId).Scan(&authorized)
		if err != nil {
			return nil, errors.New("storage failure")
		}
	}
	if authorized {
		addCacheDependency(ctx, "project:"+string(args.ProjectId)+":requirements")
	}
	return result, nil
}
