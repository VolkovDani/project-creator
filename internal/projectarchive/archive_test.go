package projectarchive_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/projectarchive"
	"github.com/VolkovDani/project-creator/internal/storage"
)

func archiveDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "archive_" + rand.Text()
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE"); admin.Close() })
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := storage.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(`INSERT INTO projects VALUES('p','w','One','','','now','now'),('p2','w','Two','','','now','now');
 INSERT INTO requirements VALUES ('r','w','p','Source',1,'now','now'),('r2','w','p2','Second',1,'now','now')`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestArchiveCancelsOnlyUnfinishedProjectWork(t *testing.T) {
	db := archiveDB(t)
	if _, err := db.Exec(`
 INSERT INTO requirement_index(workspace,project_id,requirement_id,profile,version,status,attempt,lease_until,error_code)
 VALUES ('w','p','r','profile',1,'failed','',now(),'EMBEDDING_FAILED');
 INSERT INTO requirement_summaries(workspace,project_id,requirement_id,version,profile,provenance,status,text)
 VALUES('w','p','r',1,'s','v','queued',''), ('w','p','r',1,'other','v','ready','done'), ('w','p2','r2',1,'s','v','running','');
 INSERT INTO classification_jobs(workspace,project_id,requirement_id,version,profile,status) VALUES('w','p','r',1,'c','classifying');
 INSERT INTO classification_explanation_jobs(workspace,project_id,requirement_id,request_id,request,fingerprint) VALUES('w','p','r','explain','{}','');
 INSERT INTO gitlab_runs(workspace,project_id,scope,status) VALUES('w','p','scope','running');
 INSERT INTO analysis_runs(id,workspace,project_id,status,generator_profile,embedding_profile,source_signature,sources,lease_until,worker_id)
 VALUES('a','w','p','running','g','e','s','[]',now(),'worker');
 INSERT INTO analysis_replacements VALUES('a','all',0.5,'wait',null);
 INSERT INTO analysis_pairs(id,run_id,workspace,project_id,position,left_source,right_source,generator_profile,cache_key,status)
 VALUES('done','a','w','p',1,'{}','{}','g','','completed'),('todo','a','w','p',2,'{}','{}','g','','pending');
 DELETE FROM cache_events;`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := projectarchive.Preview(ctx, db, "elsewhere", "p"); err == nil {
		t.Fatal("cross-workspace preview")
	}
	before, err := projectarchive.Preview(ctx, db, "w", "p")
	if err != nil || before.Archived || before.Pending != 4 || before.Active != 3 {
		t.Fatalf("preview %+v %v", before, err)
	}
	for _, value := range []bool{true, true, false, false} {
		state, err := projectarchive.Set(ctx, db, "w", "p", value)
		if err != nil || state.Archived != value {
			t.Fatalf("change %+v %v", state, err)
		}
		after, err := projectarchive.Preview(ctx, db, "w", "p")
		if err != nil || after.Archived != value || after.Active != 0 || after.Pending != 0 {
			t.Fatalf("after %+v %v", after, err)
		}
	}
	var ok bool
	err = db.QueryRow(`SELECT (SELECT count(*) FROM cache_events WHERE keys @> ARRAY['projects','project:p','project:p:archive'])=2
 AND (SELECT array_agg(action ORDER BY id) FROM access_audit WHERE project_id='p')=ARRAY['archive','restore']
 AND (SELECT status='completed' FROM analysis_pairs WHERE id='done')
 AND (SELECT status='failed' AND error_code='CANCELLED' FROM analysis_pairs WHERE id='todo')
 AND (SELECT text='done' AND status='ready' FROM requirement_summaries WHERE profile='other')
 AND (SELECT status='running' FROM requirement_summaries WHERE project_id='p2')
 AND (SELECT count(*) FROM active_requirements)=2`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("history, isolation, or invalidations: %v %v", ok, err)
	}
}

func TestArchiveFencesConcurrentWrites(t *testing.T) {
	db := archiveDB(t)
	// Simulate a request which passed authorization before the archive committed.
	late, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer late.Rollback()
	var allowed bool
	if err := late.QueryRow("SELECT NOT EXISTS(SELECT FROM project_archives WHERE workspace='w' AND project_id='p')").Scan(&allowed); err != nil || !allowed {
		t.Fatal(allowed, err)
	}
	if _, err := projectarchive.Set(t.Context(), db, "w", "p", true); err != nil {
		t.Fatal(err)
	}
	if _, err := late.Exec("UPDATE requirements SET text='racing edit',version=2 WHERE id='r'"); err == nil {
		t.Fatal("late update succeeded")
	}
	for _, q := range []string{
		"DELETE FROM requirements WHERE id='r'",
		"INSERT INTO requirements VALUES ('late','w','p','New',1,'now','now')",
		"INSERT INTO test_cases VALUES('w','p','case',1,'','','','','[]','[]')",
		"INSERT INTO classification_jobs(workspace,project_id,requirement_id,version,profile) VALUES('w','p','r',1,'profile')",
	} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("archived write succeeded: %s", q)
		}
	}
	if _, err := db.Exec("UPDATE requirements SET text='allowed',version=2 WHERE id='r2'"); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveRevocationRollsBackJobsAndAudit(t *testing.T) {
	db := archiveDB(t)
	if _, err := db.Exec(`INSERT INTO access_users(workspace,login) VALUES('w','alice');
 INSERT INTO project_members VALUES('w','p','alice','admin');
 INSERT INTO classification_jobs(workspace,project_id,requirement_id,version,profile) VALUES('w','p','r',1,'profile')`); err != nil {
		t.Fatal(err)
	}
	actor, err := projectaccess.Lookup(t.Context(), db, "w", "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := projectaccess.WithPrincipal(t.Context(), actor)
	if _, err = db.Exec("UPDATE project_members SET role='viewer' WHERE login='alice'"); err != nil {
		t.Fatal(err)
	}
	if _, err = projectarchive.Set(ctx, db, "w", "p", true); !errors.Is(err, projectaccess.ErrForbidden) {
		t.Fatalf("stale role: %v", err)
	}
	var untouched bool
	if err = db.QueryRow(`SELECT NOT EXISTS(SELECT FROM project_archives) AND NOT EXISTS(SELECT FROM access_audit)
 AND NOT EXISTS(SELECT FROM cache_events WHERE 'project:p:archive'=ANY(keys)) AND
 (SELECT status='queued' FROM classification_jobs WHERE requirement_id='r')`).Scan(&untouched); err != nil || !untouched {
		t.Fatalf("partial archive %v %v", untouched, err)
	}
}
