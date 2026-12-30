package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"net/http"

	"github.com/VolkovDani/project-creator/internal/joblease"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/vektah/gqlparser/v2/ast"
)

// The UI and Go server communicate over a private channel with a workspace
// bearer token. No client-supplied identity can replace that credential.
func identify(r *http.Request, db *sql.DB, ws string, cfg projectaccess.Config) (*http.Request, error) {
	if !cfg.Gateway() {
		if len(r.Header.Values("X-User-ID")) > 0 {
			return nil, projectaccess.ErrForbidden
		}
		return r.WithContext(projectaccess.WithLocalSession(r.Context(), ws)), nil
	}
	if cfg.Secret != "" && (len(r.Header.Values(cfg.SecretHeader)) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get(cfg.SecretHeader)), []byte(cfg.Secret)) != 1) {
		return nil, projectaccess.ErrForbidden
	}
	ids := r.Header.Values(cfg.Header)
	if len(ids) != 1 {
		return nil, projectaccess.ErrForbidden
	}
	p, err := projectaccess.Register(r.Context(), db, ws, ids[0], cfg.Admins)
	if err != nil {
		return nil, err
	}
	ctx := projectaccess.WithPrincipal(r.Context(), p)
	return r.WithContext(projectaccess.WithGatewaySession(ctx, ws, p)), nil
}

// Check the selected operation, including aliases, fragments, inline inputs
// and variable defaults before any resolver can observe data or start work.
type operationAccess struct {
	principal projectaccess.Principal
	variables map[string]any
	doc       *ast.QueryDocument
	mutation  bool
	writes    map[string]bool
	fields    int
	exclusive bool
}

func (a *operationAccess) check(set ast.SelectionSet) bool {
	for _, node := range set {
		switch s := node.(type) {
		case *ast.Field:
			if s.Name == "__typename" {
				continue
			}
			a.fields++
			if !a.field(s) {
				return false
			}
		case *ast.InlineFragment:
			if !a.check(s.SelectionSet) {
				return false
			}
		case *ast.FragmentSpread:
			f := a.doc.Fragments.ForName(s.Name)
			if f == nil || !a.check(f.SelectionSet) {
				return false
			}
		default:
			return false
		}
	}
	return !a.exclusive || a.fields == 1
}
func (a *operationAccess) field(f *ast.Field) bool {
	p := a.principal
	// Only the operations used by assistantmcp may use the service credential.
	if p.Login == "@mcp" {
		switch f.Name {
		case "project", "requirementsConnection", "externalProposals", "similarRequirementPairs", "saveExternalProposal":
		default:
			return false
		}
	}
	if !a.mutation {
		switch f.Name {
		case "projects", "projectsConnection", "analysisDefaultThreshold", "analysisDeletionRetentionDays", "currentAccess":
			return true
		case "accessMatrix", "accessAudit":
			return p.Login != "" // scoped in a fresh DB snapshot by the resolver
		}
	} else {
		switch f.Name {
		case "createProject":
			return !p.Restricted() || p.CanCreate
		case "setProjectCreation":
			a.exclusive = true
			return p.SystemAdmin
		case "changeProjectRoles", "leaveProject":
			a.exclusive = true
			return p.Login != "" // validated atomically by the access service
		}
	}
	arg := f.Arguments.ForName("projectId")
	if f.Name == "project" {
		arg = f.Arguments.ForName("id")
	}
	var id string
	if arg != nil {
		value, err := arg.Value.Value(a.variables)
		if err != nil {
			return false
		}
		id, _ = value.(string)
	} else if input := f.Arguments.ForName("input"); input != nil {
		value, err := input.Value.Value(a.variables)
		if err != nil {
			return false
		}
		values, _ := value.(map[string]any)
		id, _ = values["projectId"].(string)
	} else {
		return !p.Restricted() && !a.mutation
	}
	if id == "" || !p.Allows(id) {
		return false
	}
	if !a.mutation {
		return f.Name != "projectArchivePreview" || p.CanManage(id)
	}
	switch f.Name {
	case "archiveProject", "restoreProject":
		a.exclusive = true
		return p.CanManage(id)
	case "setChatModelLimit":
		if p.Restricted() {
			return false
		}
	case "indexRequirement", "updateProject", "publishGitLabComment", "changeGitLabSource", "startGitLabReview":
		if !p.CanManage(id) {
			return false
		}
	default:
		if !p.CanEdit(id) {
			return false
		}
	}
	switch f.Name {
	case "suggestGlossaryDefinition", "requestTestCaseAssistance", "startTestCaseImpact", "buildProcessGraph", "startProcessGraph", "processGraphBatch", "startGitLabReview", "publishGitLabComment", "changeGitLabSource":
		a.writes[id] = true
	default:
		if _, ok := a.writes[id]; !ok {
			a.writes[id] = false
		}
	}
	return true
}

func authorizeOperation(ctx context.Context, db *sql.DB, ws string, doc *ast.QueryDocument, name string, vars map[string]any) (context.Context, context.CancelFunc, bool) {
	op := doc.Operations.ForName(name)
	if op == nil || op.Operation == ast.Subscription {
		return ctx, nil, false
	}
	p, _ := projectaccess.FromContext(ctx)
	if p.Login == "" && op.Operation == ast.Query {
		return ctx, nil, true
	}
	a := operationAccess{principal: p, doc: doc, mutation: op.Operation == ast.Mutation, variables: map[string]any{}, writes: map[string]bool{}}
	for _, v := range op.VariableDefinitions {
		if value, ok := vars[v.Variable]; ok {
			a.variables[v.Variable] = value
		} else if v.DefaultValue != nil {
			value, err := v.DefaultValue.Value(nil)
			if err != nil {
				return ctx, nil, false
			}
			a.variables[v.Variable] = value
		}
	}
	if !a.check(op.SelectionSet) {
		return ctx, nil, false
	}
	child := ctx
	var stops []context.CancelFunc
	cancel := func() {
		for _, stop := range stops {
			stop()
		}
	}
	for id, watch := range a.writes {
		next, stop, ok := joblease.Project(child, db, ws, id, watch)
		if !ok {
			cancel()
			return ctx, nil, false
		}
		child = next
		stops = append(stops, stop)
	}
	return child, cancel, true
}
