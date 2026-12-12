CREATE TABLE project_archives (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 archived_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace, project_id),
 FOREIGN KEY(workspace, project_id) REFERENCES projects(workspace,id)
);

-- Readers keep their original view. Automatic catch-up and worker claims
-- must ignore archived projects even after a restart or profile change.
CREATE VIEW work_requirements AS
 SELECT r.* FROM active_requirements r WHERE NOT EXISTS (
   SELECT FROM project_archives a WHERE a.workspace=r.workspace AND a.project_id=r.project_id
 );

-- Admission and archive use the same transaction lock as queue writes and
-- the outbox. Catch requests that passed the API check just before archive.
CREATE FUNCTION check_project_active() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE w TEXT; p TEXT;
BEGIN
 PERFORM pg_advisory_xact_lock(724183092);
 IF TG_OP='DELETE' THEN w:=OLD.workspace; p:=OLD.project_id;
 ELSE w:=NEW.workspace; p:=NEW.project_id; END IF;
 IF EXISTS(SELECT FROM project_archives WHERE workspace=w AND project_id=p) THEN
  RAISE EXCEPTION 'project archived' USING ERRCODE='23514';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER project_job BEFORE INSERT OR UPDATE OF status ON requirement_index
 FOR EACH ROW WHEN (NEW.status IN ('pending','queued','running')) EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT OR UPDATE OF status ON requirement_summaries
 FOR EACH ROW WHEN (NEW.status IN ('queued','running')) EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT OR UPDATE OF status ON classification_jobs
 FOR EACH ROW WHEN (NEW.status IN ('queued','classifying')) EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT ON classification_backfills
 FOR EACH ROW WHEN (NEW.project_id<>'') EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT ON classification_explanation_jobs
 FOR EACH ROW WHEN (NEW.status='pending') EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT OR UPDATE OF status ON analysis_runs
 FOR EACH ROW WHEN (NEW.status='running') EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_job BEFORE INSERT ON gitlab_runs
 FOR EACH ROW EXECUTE FUNCTION check_project_active();

-- Also reject a late edit from a request admitted before the project was
-- archived. Guard content changes, leaving reads and cache eviction intact.
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE OR DELETE ON requirements
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE OR DELETE ON glossary_terms
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT ON requirement_classifications
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT ON external_proposals
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE ON test_cases
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE ON requirement_effective_revisions
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT ON test_case_impact_reports
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE ON test_case_impact_edits
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE ON process_graph_cache
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
-- Every human GitLab decision updates its review in the same transaction.
CREATE TRIGGER project_active BEFORE INSERT OR UPDATE ON gitlab_reviews
 FOR EACH ROW EXECUTE FUNCTION check_project_active();
CREATE TRIGGER gitlab_write_order BEFORE INSERT OR UPDATE ON gitlab_runs
 FOR EACH STATEMENT EXECUTE FUNCTION lock_index_queue_writes();

-- Worker claims and lease renewals only change ownership, not the revision.
-- Skip the outbox lock for them to avoid taking it after locking a run row
-- while archive takes it before locking that same row.
DROP TRIGGER analysis_runs_cache_event ON analysis_runs;
CREATE TRIGGER analysis_runs_cache_event AFTER INSERT OR DELETE ON analysis_runs
 FOR EACH ROW EXECUTE FUNCTION record_analysis_cache_change();
CREATE TRIGGER analysis_runs_cache_revision AFTER UPDATE ON analysis_runs
 FOR EACH ROW WHEN (NEW.revision IS DISTINCT FROM OLD.revision)
 EXECUTE FUNCTION record_analysis_cache_change();
