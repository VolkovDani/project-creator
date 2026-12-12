// Package joblease stops provider calls when a durable attempt is revoked.
package joblease

import (
	"context"
	"database/sql"
	"time"
)

// Watch checks the actual attempt rather than just the archive flag. Even a
// restore between polls must not keep an old call alive. Publication still
// has to check ownership in the committing transaction.
func Watch(parent context.Context, owned func(context.Context) bool) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	if !owned(ctx) {
		cancel()
		return ctx, cancel
	}
	return poll(ctx, cancel, owned)
}

func poll(ctx context.Context, cancel context.CancelFunc, owned func(context.Context) bool) (context.Context, context.CancelFunc) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !owned(ctx) {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(); <-done }
}

// Project guards synchronous work without a durable queue row. Remember
// the last archive action, so an immediate restore cannot revive a request.
func Project(ctx context.Context, db *sql.DB, workspace, project string, watch bool) (context.Context, context.CancelFunc, bool) {
	const revisionQuery = `SELECT coalesce(max(id),0) FROM access_audit
 WHERE workspace=$1 AND project_id=$2 AND action='archive'
 HAVING NOT EXISTS(SELECT FROM project_archives WHERE workspace=$1 AND project_id=$2)`
	var revision int64
	if err := db.QueryRowContext(ctx, revisionQuery, workspace, project).Scan(&revision); err != nil {
		return ctx, nil, false
	}
	if !watch {
		return ctx, func() {}, true
	}
	call, stop := context.WithCancel(ctx)
	call, cancel := poll(call, stop, func(c context.Context) bool {
		var current int64
		return db.QueryRowContext(c, revisionQuery, workspace, project).Scan(&current) == nil && current == revision
	})
	return call, cancel, true
}
