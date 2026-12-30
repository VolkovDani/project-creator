package graph

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"time"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/chatlimit"
	"github.com/VolkovDani/project-creator/internal/classification"
	"github.com/VolkovDani/project-creator/internal/explanation"
	"github.com/VolkovDani/project-creator/internal/gitlabreview"
	"github.com/VolkovDani/project-creator/internal/glossary"
	"github.com/VolkovDani/project-creator/internal/processgraph"
	"github.com/VolkovDani/project-creator/internal/processgraphcache"
	"github.com/VolkovDani/project-creator/internal/project"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/proposal"
	"github.com/VolkovDani/project-creator/internal/rag"
	"github.com/VolkovDani/project-creator/internal/summary"
	"github.com/VolkovDani/project-creator/internal/testcaseassistant"
	"github.com/VolkovDani/project-creator/internal/testcaseimpact"
	graphql "github.com/graph-gophers/graphql-go"
)

type workspaceKey struct{}
type budgetKey struct{}

func WithBudget(ctx context.Context) context.Context {
	return context.WithValue(ctx, budgetKey{}, new(atomic.Int64))
}
func consume(ctx context.Context) error {
	budget, ok := ctx.Value(budgetKey{}).(*atomic.Int64)
	if !ok || budget.Add(1) > 100 {
		return errors.New("query operation limit exceeded")
	}
	return nil
}

func WithWorkspace(ctx context.Context, workspace string) context.Context {
	return context.WithValue(ctx, workspaceKey{}, workspace)
}
func workspace(ctx context.Context) string { v, _ := ctx.Value(workspaceKey{}).(string); return v }

type Resolver struct {
	GitLab            *gitlabreview.Service
	ImpactReports     *testcaseimpact.Store
	ImpactScanner     *testcaseimpact.Scanner
	TestCaseAssistant *testcaseassistant.Service
	ChatLimits        *chatlimit.Store
	BackgroundGraphs  *processgraph.BackgroundRuns
	GraphDrafts       *processgraphcache.Store
	ProcessGraphRuns  *processgraph.RunStore
	ProcessGraphs     processgraph.Generator
	Proposals         *proposal.Service
	Explanations      *explanation.Service
	Classifications   *classification.Service
	Definitions       glossary.DefinitionGenerator
	DefinitionCache   *glossary.DefinitionCache
	Summaries         *summary.Service
	DB                *sql.DB
	RAG               *rag.Service
	Analysis          *analysis.Service
}

func validateProject(input ProjectInput) (project.Input, *CreateProjectPayload) {
	in, errs := project.Validate(project.Input{Name: input.Name, Goal: input.Goal, Description: input.Description})
	p := &CreateProjectPayload{FieldErrors: []*FieldError{}}
	for _, e := range errs {
		params := []*ErrorParam{}
		for k, v := range e.Params {
			params = append(params, &ErrorParam{Key: k, Value: int32(v)})
		}
		p.FieldErrors = append(p.FieldErrors, &FieldError{Path: e.Path, Code: e.Code, MessageKey: e.MessageKey, Params: params})
	}
	return in, p
}

func (r *Resolver) CreateProject(ctx context.Context, args CreateProjectArgs) (*CreateProjectPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	principal, _ := projectaccess.FromContext(ctx)
	if principal.Login != "" && !principal.CanCreate {
		return nil, projectaccess.ErrForbidden
	}
	in, p := validateProject(args.Input)
	if len(p.FieldErrors) > 0 {
		return p, nil
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	item := &Project{ID: graphql.ID(hex.EncodeToString(id)), Name: in.Name, Goal: in.Goal, Description: in.Description, CreatedAt: now, UpdatedAt: now}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, accessError(err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO projects(id,workspace,name,goal,description,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, item.ID, workspace(ctx), item.Name, item.Goal, item.Description, item.CreatedAt, item.UpdatedAt)
	if err != nil {
		return nil, accessError(err)
	}
	if err = projectaccess.AssignCreator(ctx, tx, workspace(ctx), string(item.ID)); err != nil {
		return nil, accessError(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, accessError(err)
	}
	if principal.Login != "" {
		item.Role = "admin"
	}
	p.Project = item
	return p, nil
}

func (r *Resolver) UpdateProject(ctx context.Context, args UpdateProjectArgs) (*CreateProjectPayload, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	principal, _ := projectaccess.FromContext(ctx)
	if !principal.CanManage(string(args.ProjectId)) {
		return nil, projectaccess.ErrForbidden
	}
	in, p := validateProject(args.Input)
	if len(p.FieldErrors) > 0 {
		return p, nil
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, accessError(err)
	}
	defer tx.Rollback()
	// Serialize with archive and role changes, then recheck the grant and
	// archive flag in the UPDATE statement's fresh snapshot.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724183092)"); err != nil {
		return nil, accessError(err)
	}
	item := &Project{ID: args.ProjectId, Name: in.Name, Goal: in.Goal, Description: in.Description, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	err = tx.QueryRowContext(ctx, `UPDATE projects p SET name=$3,goal=$4,description=$5,updated_at=$6
 WHERE p.workspace=$1 AND p.id=$2
 AND NOT EXISTS(SELECT FROM project_archives WHERE workspace=$1 AND project_id=$2)
 AND (NOT $7 OR EXISTS(SELECT FROM project_members WHERE workspace=$1 AND project_id=$2 AND login=$8 AND role='admin'))
 RETURNING created_at`, workspace(ctx), item.ID, item.Name, item.Goal, item.Description, item.UpdatedAt, principal.Restricted(), principal.Login).Scan(&item.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, projectaccess.ErrForbidden
	}
	if err != nil {
		return nil, accessError(err)
	}
	if err = tx.Commit(); err != nil {
		return nil, accessError(err)
	}
	item.Role = principal.Roles[string(item.ID)]
	p.Project = item
	return p, nil
}

// Use the same membership predicate for details, both paginators and counts.
// Never hydrate projects the viewer cannot read.
const projectColumns = `SELECT p.id,p.name,p.goal,p.description,p.created_at,p.updated_at,COALESCE(m.role,''),a.project_id IS NOT NULL`
const visibleProjects = ` FROM projects p
 LEFT JOIN project_members m ON m.workspace=p.workspace AND m.project_id=p.id AND m.login=$2
 LEFT JOIN project_archives a ON a.workspace=p.workspace AND a.project_id=p.id
 WHERE p.workspace=$1 AND (NOT $3 OR m.login IS NOT NULL)`
const projectList = visibleProjects + ` AND (a.project_id IS NOT NULL)=$4`

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	p := &Project{}
	err := row.Scan(&p.ID, &p.Name, &p.Goal, &p.Description, &p.CreatedAt, &p.UpdatedAt, &p.Role, &p.Archived)
	return p, err
}

func (r *Resolver) Project(ctx context.Context, args ProjectArgs) (*Project, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	principal, _ := projectaccess.FromContext(ctx)
	if !principal.Allows(string(args.ID)) {
		return nil, nil
	}
	item, err := scanProject(r.DB.QueryRowContext(ctx, projectColumns+visibleProjects+` AND p.id=$4`, workspace(ctx), principal.Login, principal.Restricted(), args.ID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, accessError(err)
	}
	return item, nil
}

func (r *Resolver) Projects(ctx context.Context, args ProjectsArgs) ([]*Project, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	if args.Limit < 1 || args.Limit > 100 || args.Offset < 0 {
		return nil, errors.New("invalid pagination")
	}
	principal, _ := projectaccess.FromContext(ctx)
	rows, err := r.DB.QueryContext(ctx, projectColumns+projectList+` ORDER BY p.created_at,p.id LIMIT $5 OFFSET $6`, workspace(ctx), principal.Login, principal.Restricted(), false, args.Limit, args.Offset)
	if err != nil {
		return nil, accessError(err)
	}
	defer rows.Close()
	return scanProjects(rows)
}

func scanProjects(rows *sql.Rows) ([]*Project, error) {
	out := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, accessError(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, accessError(err)
	}
	return out, nil
}
