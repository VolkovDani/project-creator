package projectaccess

import (
	"context"
	"database/sql"
	"errors"
)

var (
	// ErrUnavailable deliberately covers missing, archived and forbidden sources.
	ErrUnavailable = errors.New("source unavailable")
	// ErrScopeChanged requires callers to discard retained data and start again.
	ErrScopeChanged = errors.New("access scope changed")
)

// Actor can only be obtained from a session installed by the authentication
// boundary. Its zero value never grants local access.
type Actor struct {
	workspace, login  string
	gateway, verified bool
}

type actorKey struct{}

// WithLocalSession is for the authenticated local installation boundary only.
// The gate independently verifies that the database still permits local mode.
func WithLocalSession(ctx context.Context, workspace string) context.Context {
	return context.WithValue(ctx, actorKey{}, Actor{workspace: workspace, verified: true})
}

// WithGatewaySession is for the trusted gateway authentication boundary only.
func WithGatewaySession(ctx context.Context, workspace string, p Principal) context.Context {
	return context.WithValue(ctx, actorKey{}, Actor{
		workspace: workspace, login: p.Login, gateway: true, verified: true,
	})
}

func ActorFromContext(ctx context.Context) Actor {
	actor, _ := ctx.Value(actorKey{}).(Actor)
	return actor
}

type SourceKind string

const (
	ProjectSource     SourceKind = "project"
	RequirementSource SourceKind = "requirement"
	GlossarySource    SourceKind = "glossary"
	TestCaseSource    SourceKind = "test_case"
)

// An empty ID requests collection access. Resource reads must supply their ID.
type Source struct {
	Kind SourceKind
	ID   string
}

type Scope struct {
	Workspace, ProjectID, ActorID string
	RightsRevision                int64
}

// SourcePolicy checks additional restrictions in the same snapshot as the
// project decision. Collection policies must only permit scoped collection
// reads; their adapters must enforce any per-resource restrictions as well.
type SourcePolicy func(context.Context, *sql.Tx, Scope, string) (bool, error)

type Gate struct {
	db       *sql.DB
	cfg      Config
	policies map[SourceKind]SourcePolicy
}

// NewGate registers the built-in project sources. Optional policies register
// additional source kinds and cannot replace the built-in checks.
func NewGate(db *sql.DB, cfg Config, extra ...map[SourceKind]SourcePolicy) *Gate {
	policies := map[SourceKind]SourcePolicy{
		ProjectSource: func(_ context.Context, _ *sql.Tx, _ Scope, id string) (bool, error) {
			return id == "", nil
		},
		RequirementSource: tablePolicy("active_requirements"),
		GlossarySource:    tablePolicy("glossary_terms"),
		TestCaseSource:    tablePolicy("test_cases"),
	}
	for _, group := range extra {
		for kind, policy := range group {
			if _, exists := policies[kind]; !exists && kind != "" && policy != nil {
				policies[kind] = policy
			}
		}
	}
	return &Gate{db: db, cfg: cfg, policies: policies}
}

// table is always a constant supplied by NewGate, never a request parameter.
func tablePolicy(table string) SourcePolicy {
	return func(ctx context.Context, tx *sql.Tx, scope Scope, id string) (bool, error) {
		if id == "" {
			return true, nil
		}
		var exists bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM "+table+
			" WHERE workspace=$1 AND project_id=$2 AND id=$3)",
			scope.Workspace, scope.ProjectID, id).Scan(&exists)
		return exists, err
	}
}

// operationalError preserves error identity without exposing database details.
type operationalError struct{ cause error }

func (e operationalError) Error() string { return "source authorization unavailable" }
func (e operationalError) Unwrap() error { return e.cause }

func safeError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case errors.Is(err, ErrUnavailable):
		return ErrUnavailable
	case errors.Is(err, ErrScopeChanged):
		return ErrScopeChanged
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	return operationalError{err}
}

func (g *Gate) authorize(ctx context.Context, tx *sql.Tx, actor Actor, project string, source Source) (Scope, error) {
	if !actor.verified || actor.workspace == "" || project == "" || actor.gateway != g.cfg.Gateway() {
		return Scope{}, ErrUnavailable
	}
	policy, registered := g.policies[source.Kind]
	if !registered {
		return Scope{}, ErrUnavailable
	}
	scope := Scope{Workspace: actor.workspace, ProjectID: project}
	if actor.gateway {
		// In particular, a missing gateway identity and the MCP service
		// identity cannot become a local or administrator session.
		login, err := NormalizeLogin(actor.login)
		if err != nil || login != actor.login {
			return Scope{}, ErrUnavailable
		}
		p, err := lookup(ctx, tx, actor.workspace, login, g.cfg.Admins)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrForbidden) {
			return Scope{}, ErrUnavailable
		}
		if err != nil {
			return Scope{}, safeError(ctx, err)
		}
		if !p.Allows(project) {
			return Scope{}, ErrUnavailable
		}
		scope.ActorID, scope.RightsRevision = p.Login, p.Revision
	} else {
		var gatewayUsers bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM access_users)").Scan(&gatewayUsers); err != nil {
			return Scope{}, safeError(ctx, err)
		}
		if gatewayUsers {
			return Scope{}, ErrUnavailable
		}
		scope.ActorID = "[local]"
		if err := tx.QueryRowContext(ctx, latestRevision, actor.workspace).Scan(&scope.RightsRevision); err != nil {
			return Scope{}, safeError(ctx, err)
		}
	}
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM projects p
		WHERE p.workspace=$1 AND p.id=$2 AND NOT EXISTS(
			SELECT FROM project_archives a WHERE a.workspace=p.workspace AND a.project_id=p.id))`,
		scope.Workspace, project).Scan(&active)
	if err != nil {
		return Scope{}, safeError(ctx, err)
	}
	if !active {
		return Scope{}, ErrUnavailable
	}
	visible, err := policy(ctx, tx, scope, source.ID)
	if err != nil {
		return Scope{}, safeError(ctx, err)
	}
	if !visible {
		return Scope{}, ErrUnavailable
	}
	return scope, nil
}

func (g *Gate) snapshot(ctx context.Context) (*sql.Tx, error) {
	tx, err := g.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, safeError(ctx, err)
	}
	return tx, nil
}

func (g *Gate) Authorize(ctx context.Context, actor Actor, project string, source Source) (Scope, error) {
	tx, err := g.snapshot(ctx)
	if err != nil {
		return Scope{}, err
	}
	defer tx.Rollback()
	scope, err := g.authorize(ctx, tx, actor, project, source)
	if err != nil {
		return Scope{}, err
	}
	if err = tx.Commit(); err != nil {
		return Scope{}, safeError(ctx, err)
	}
	return scope, nil
}

// Read invokes a trusted, scope-constrained reader only after authorization,
// within the same consistent snapshot. The callback must not perform inference.
func (g *Gate) Read(ctx context.Context, actor Actor, project string, source Source, read func(context.Context, *sql.Tx, Scope) error) error {
	tx, err := g.snapshot(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scope, err := g.authorize(ctx, tx, actor, project, source)
	if err != nil {
		return err
	}
	if err = read(ctx, tx, scope); err != nil {
		return safeError(ctx, err)
	}
	if err = tx.Commit(); err != nil {
		return safeError(ctx, err)
	}
	return nil
}

// Recheck validates every dependency, including those omitted from citations.
// Any rights revision change invalidates retained content.
func (g *Gate) Recheck(ctx context.Context, actor Actor, scope Scope, sources ...Source) error {
	if len(sources) == 0 {
		return ErrUnavailable
	}
	for _, source := range sources {
		if source.Kind != ProjectSource && source.ID == "" {
			return ErrUnavailable
		}
	}
	tx, err := g.snapshot(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, source := range sources {
		current, err := g.authorize(ctx, tx, actor, scope.ProjectID, source)
		if err != nil {
			return err
		}
		if current != scope {
			return ErrScopeChanged
		}
	}
	if err = tx.Commit(); err != nil {
		return safeError(ctx, err)
	}
	return nil
}

// Use rechecks before and after an asynchronous operation without keeping a
// transaction open. Stage its result privately until Use succeeds.
func (g *Gate) Use(ctx context.Context, actor Actor, scope Scope, sources []Source, use func() error) error {
	if err := g.Recheck(ctx, actor, scope, sources...); err != nil {
		return err
	}
	if err := use(); err != nil {
		return safeError(ctx, err)
	}
	return g.Recheck(ctx, actor, scope, sources...)
}

// Write performs a short authorized cache write while holding the same lock
// used by permission and project mutations. The callback must not run inference.
func (g *Gate) Write(ctx context.Context, actor Actor, scope Scope, source Source, write func(context.Context, *sql.Tx, Scope) error) error {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return safeError(ctx, err)
	}
	defer tx.Rollback()
	if err = lockChanges(ctx, tx); err != nil {
		return safeError(ctx, err)
	}
	current, err := g.authorize(ctx, tx, actor, scope.ProjectID, source)
	if err != nil {
		return err
	}
	if current != scope {
		return ErrScopeChanged
	}
	if err = write(ctx, tx, current); err != nil {
		return safeError(ctx, err)
	}
	if err = tx.Commit(); err != nil {
		return safeError(ctx, err)
	}
	return nil
}
