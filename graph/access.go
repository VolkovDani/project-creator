package graph

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	graphql "github.com/graph-gophers/graphql-go"
)

func (r *Resolver) CurrentAccess(ctx context.Context) (*CurrentAccess, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	p, _ := projectaccess.FromContext(ctx)
	addCacheDependency(ctx, "access")
	return &CurrentAccess{Login: p.Login, Gateway: p.Login != "", SystemAdmin: p.SystemAdmin, CanCreateProjects: p.Login == "" || p.CanCreate, Revision: strconv.FormatInt(p.Revision, 10)}, nil
}

func accessProjectID(id *graphql.ID) string {
	if id == nil {
		return ""
	}
	return string(*id)
}

func accessError(err error) error {
	if errors.Is(err, projectaccess.ErrForbidden) {
		return projectaccess.ErrForbidden
	}
	return errors.New("storage failure")
}

func (r *Resolver) AccessMatrix(ctx context.Context, args AccessMatrixArgs) (*AccessMatrix, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	snapshot, err := projectaccess.Matrix(ctx, r.DB, workspace(ctx), accessProjectID(args.ProjectId), args.WithoutAdmins != nil && *args.WithoutAdmins)
	if err != nil {
		return nil, accessError(err)
	}
	addCacheDependency(ctx, "access")
	addCacheDependency(ctx, "directory")
	addCacheDependency(ctx, "projects")
	result := &AccessMatrix{Revision: strconv.FormatInt(snapshot.Revision, 10), SystemAdmins: snapshot.SystemAdmins}
	for _, u := range snapshot.Users {
		result.Users = append(result.Users, &AccessUser{Login: u.Login, CanCreateProjects: u.CanCreate})
	}
	for _, p := range snapshot.Projects {
		item := &AccessProject{ProjectId: graphql.ID(p.ID), Name: p.Name, Archived: p.Archived}
		for _, m := range p.Members {
			item.Members = append(item.Members, &ProjectMember{Login: m.Login, Role: m.Role})
		}
		result.Projects = append(result.Projects, item)
	}
	return result, nil
}

func (r *Resolver) AccessAudit(ctx context.Context, args AccessAuditArgs) (*AccessAuditPage, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	first, err := connectionSize(&args.First)
	if err != nil {
		return nil, err
	}
	id := accessProjectID(args.ProjectId)
	p, _ := projectaccess.FromContext(ctx)
	scope := p.CursorScope(workspace(ctx)) + "\x00" + id
	var before int64
	if args.After != nil {
		cursor, err := decodeConnectionCursor(*args.After, "access-audit", scope)
		if err != nil {
			return nil, err
		}
		before, err = strconv.ParseInt(cursor.ID, 10, 64)
		if err != nil || before <= 0 {
			return nil, errors.New("invalid pagination cursor")
		}
	}
	entries, err := projectaccess.Audit(ctx, r.DB, workspace(ctx), id, first+1, before)
	if err != nil {
		return nil, accessError(err)
	}
	addCacheDependency(ctx, "access")
	addCacheDependency(ctx, "directory")
	addCacheDependency(ctx, "projects")
	result := &AccessAuditPage{PageInfo: &PageInfo{HasNextPage: len(entries) > first}}
	for _, e := range entries[:min(len(entries), first)] {
		key := strconv.FormatInt(e.ID, 10)
		item := &AccessAuditEntry{ID: graphql.ID(key), Actor: e.Actor, Login: e.Login, ProjectName: e.ProjectName, Action: e.Action, PreviousValue: e.PreviousValue, NewValue: e.NewValue, CreatedAt: e.CreatedAt.UTC().Format(time.RFC3339Nano)}
		if e.ProjectID != "" {
			project := graphql.ID(e.ProjectID)
			item.ProjectId = &project
		}
		result.Items = append(result.Items, item)
		cursor := encodeConnectionCursor("access-audit", scope, key, key)
		result.PageInfo.EndCursor = &cursor
	}
	return result, nil
}

func mutateAccess(ctx context.Context, revision string, apply func(int64) error) (*AccessResult, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	value, err := strconv.ParseInt(revision, 10, 64)
	if err != nil || value < 0 {
		return &AccessResult{Status: "invalid"}, nil
	}
	switch err = apply(value); err {
	case nil:
		addCacheDependency(ctx, "access")
		return &AccessResult{Status: "ok"}, nil
	case projectaccess.ErrStale:
		return &AccessResult{Status: "stale"}, nil
	case projectaccess.ErrInvalid:
		return &AccessResult{Status: "invalid"}, nil
	case projectaccess.ErrForbidden:
		return &AccessResult{Status: "forbidden"}, nil
	case projectaccess.ErrLastAdmin:
		return &AccessResult{Status: "lastAdmin"}, nil
	default:
		return nil, accessError(err)
	}
}

func (r *Resolver) ChangeProjectRoles(ctx context.Context, args ChangeProjectRolesArgs) (*AccessResult, error) {
	return mutateAccess(ctx, args.Revision, func(revision int64) error {
		changes := make([]projectaccess.Change, len(args.Changes))
		for i, c := range args.Changes {
			changes[i] = projectaccess.Change{ProjectID: string(c.ProjectId), Login: c.Login, PreviousRole: c.PreviousRole, Role: c.Role}
		}
		return projectaccess.ChangeRoles(ctx, r.DB, workspace(ctx), changes, revision)
	})
}
func (r *Resolver) SetProjectCreation(ctx context.Context, args SetProjectCreationArgs) (*AccessResult, error) {
	return mutateAccess(ctx, args.Revision, func(revision int64) error {
		return projectaccess.SetCreation(ctx, r.DB, workspace(ctx), args.Login, args.Allowed, revision)
	})
}
func (r *Resolver) LeaveProject(ctx context.Context, args LeaveProjectArgs) (*AccessResult, error) {
	return mutateAccess(ctx, args.Revision, func(revision int64) error {
		return projectaccess.Leave(ctx, r.DB, workspace(ctx), string(args.ProjectId), revision)
	})
}
