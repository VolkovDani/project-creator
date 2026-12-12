package graph

import (
	"context"

	"github.com/VolkovDani/project-creator/internal/projectarchive"
	graphql "github.com/graph-gophers/graphql-go"
)

func (r *Resolver) ProjectArchivePreview(ctx context.Context, args ProjectArchivePreviewArgs) (*ProjectArchivePreview, error) {
	return r.projectArchive(ctx, args.ProjectId, nil)
}
func (r *Resolver) ArchiveProject(ctx context.Context, args ArchiveProjectArgs) (*ProjectArchivePreview, error) {
	archive := true
	return r.projectArchive(ctx, args.ProjectId, &archive)
}
func (r *Resolver) RestoreProject(ctx context.Context, args RestoreProjectArgs) (*ProjectArchivePreview, error) {
	archive := false
	return r.projectArchive(ctx, args.ProjectId, &archive)
}

func (r *Resolver) projectArchive(ctx context.Context, id graphql.ID, change *bool) (*ProjectArchivePreview, error) {
	if err := consume(ctx); err != nil {
		return nil, err
	}
	ws, p := workspace(ctx), string(id)
	var state projectarchive.State
	var err error
	if change == nil {
		state, err = projectarchive.Preview(ctx, r.DB, ws, p)
	} else {
		state, err = projectarchive.Set(ctx, r.DB, ws, p, *change)
	}
	if err != nil {
		return nil, accessError(err)
	}
	addCacheDependency(ctx, "project:"+p+":archive")
	state.Active += r.BackgroundGraphs.Active(ws, p)
	state.Pending += r.ProcessGraphRuns.Pending(ws, p)
	if change != nil && *change {
		r.BackgroundGraphs.CancelProject(ws, p)
		r.ProcessGraphRuns.CancelProject(ws, p)
	}
	return &ProjectArchivePreview{ProjectId: id, Archived: state.Archived, Active: state.Active, Pending: state.Pending}, nil
}
