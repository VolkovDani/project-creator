// Package projectarchive coordinates the project flag, durable queues and audit.
package projectarchive

import (
	"context"
	"database/sql"

	"github.com/VolkovDani/project-creator/internal/analysis"
	"github.com/VolkovDani/project-creator/internal/projectaccess"
)

type State struct {
	Archived        bool
	Pending, Active int32
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Each analysis and replacement is a single job, regardless of pair count.
func Preview(ctx context.Context, db queryer, workspace, project string) (State, error) {
	var state State
	principal, _ := projectaccess.FromContext(ctx)
	if !principal.CanManage(project) {
		return state, projectaccess.ErrForbidden
	}
	err := db.QueryRowContext(ctx, `
 WITH jobs(active) AS (
   SELECT worker_id<>'' FROM analysis_runs WHERE workspace=$1 AND project_id=$2 AND status='running'
   UNION ALL SELECT false FROM analysis_replacements q JOIN analysis_runs r ON r.id=q.run_id
       WHERE r.workspace=$1 AND r.project_id=$2 AND q.successor_id IS NULL
   UNION ALL SELECT status='running' OR (status='pending' AND attempt<>'') FROM requirement_index
       WHERE workspace=$1 AND project_id=$2 AND (status IN ('queued','running','pending')
         OR (status='failed' AND error_code='EMBEDDING_FAILED' AND attempts<3))
   UNION ALL SELECT status='running' FROM requirement_summaries WHERE workspace=$1 AND project_id=$2 AND status IN ('queued','running')
   UNION ALL SELECT status='classifying' FROM classification_jobs WHERE workspace=$1 AND project_id=$2 AND status IN ('queued','classifying')
   UNION ALL SELECT false FROM classification_backfills WHERE workspace=$1 AND project_id=$2
   UNION ALL SELECT coalesce(lease_until>now(),false) FROM classification_explanation_jobs WHERE workspace=$1 AND project_id=$2 AND status='pending'
   UNION ALL SELECT true FROM gitlab_runs WHERE workspace=$1 AND project_id=$2 AND status='running'
 )
 SELECT EXISTS(SELECT FROM project_archives WHERE workspace=$1 AND project_id=$2),
    (SELECT count(*) FROM jobs WHERE NOT active),(SELECT count(*) FROM jobs WHERE active)
 FROM projects WHERE workspace=$1 AND id=$2`, workspace, project).Scan(&state.Archived, &state.Pending, &state.Active)
	if err == sql.ErrNoRows {
		return state, projectaccess.ErrForbidden
	}
	return state, err
}

func Set(ctx context.Context, db *sql.DB, workspace, project string, archive bool) (State, error) {
	principal, _ := projectaccess.FromContext(ctx)
	if !principal.CanManage(project) {
		return State{}, projectaccess.ErrForbidden
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`); err != nil {
		return State{}, err
	}
	state, err := Preview(ctx, tx, workspace, project)
	if err != nil || state.Archived == archive {
		return state, err
	}
	if archive {
		if _, err = tx.ExecContext(ctx, `INSERT INTO project_archives(workspace,project_id) VALUES($1,$2)`, workspace, project); err != nil {
			return State{}, err
		}
		err = analysis.CancelProject(ctx, tx, workspace, project)
		if err != nil {
			return State{}, err
		}
		for _, query := range cancelJobs {
			if _, err = tx.ExecContext(ctx, query, workspace, project); err != nil {
				return State{}, err
			}
		}
	} else if _, err = tx.ExecContext(ctx, `DELETE FROM project_archives WHERE workspace=$1 AND project_id=$2`, workspace, project); err != nil {
		return State{}, err
	}
	if err = projectaccess.RecordArchive(ctx, tx, workspace, project, archive); err != nil {
		return State{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO cache_events(id,workspace,keys)
 VALUES(gen_random_uuid()::text,$1,ARRAY['projects','project:'||$2,'project:'||$2||':archive'])`, workspace, project); err != nil {
		return State{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1)`); err != nil {
		return State{}, err
	}
	state.Archived = archive
	return state, tx.Commit()
}

// Invalidate attempt tokens as well as status. A late provider response must
// remain unable to publish even if the project was immediately restored.
var cancelJobs = []string{
	`UPDATE requirement_index SET status='failed',attempt='',error_code='CANCELLED',lease_until=clock_timestamp()
 WHERE workspace=$1 AND project_id=$2 AND (status IN ('queued','running','pending')
    OR (status='failed' AND error_code='EMBEDDING_FAILED' AND attempts<3))`,
	`UPDATE requirement_summaries SET status='cancelled',attempt='',error_code='CANCELLED'
 WHERE workspace=$1 AND project_id=$2 AND status IN ('queued','running')`,
	`UPDATE classification_jobs SET status='failed',attempt='',error_code='CANCELLED'
 WHERE workspace=$1 AND project_id=$2 AND status IN ('queued','classifying')`,
	`DELETE FROM classification_backfills WHERE workspace=$1 AND project_id=$2`,
	`UPDATE classification_explanation_jobs SET status='cancelled',lease_until=NULL
 WHERE workspace=$1 AND project_id=$2 AND status='pending'`,
	`UPDATE gitlab_runs SET status='cancelled' WHERE workspace=$1 AND project_id=$2 AND status='running'`,
}
