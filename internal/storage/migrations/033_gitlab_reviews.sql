CREATE TABLE gitlab_review_cache (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL, cache_key TEXT NOT NULL,
 result JSONB NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace,project_id,cache_key),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);

CREATE TABLE gitlab_runs (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL, scope TEXT NOT NULL,
 status TEXT NOT NULL, warning TEXT NOT NULL DEFAULT '', started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 scheduled_day TEXT NOT NULL DEFAULT '', checked INTEGER NOT NULL DEFAULT 0,
 failed INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(workspace,project_id,scope),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);

-- Retain superseded snapshots and human decisions independently of AI cache eviction.
CREATE TABLE gitlab_reviews (
 id TEXT PRIMARY KEY, workspace TEXT NOT NULL, project_id TEXT NOT NULL, scope TEXT NOT NULL,
 issue TEXT NOT NULL, snapshot TEXT NOT NULL, report JSONB NOT NULL,
 checked_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(), current BOOLEAN NOT NULL DEFAULT true,
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX gitlab_one_current ON gitlab_reviews(workspace,project_id,scope,issue) WHERE current;
CREATE INDEX gitlab_queue ON gitlab_reviews(workspace,project_id,scope,checked_at DESC,id DESC) WHERE current;
CREATE TABLE gitlab_decisions (
 proposal_id TEXT PRIMARY KEY, review_id TEXT NOT NULL REFERENCES gitlab_reviews(id) ON DELETE CASCADE,
 status TEXT NOT NULL CHECK(status IN ('accepted','linked','rejected')),
 requirement_id TEXT NOT NULL, accepted_text TEXT NOT NULL, decided_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE FUNCTION gitlab_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 PERFORM pg_advisory_xact_lock(724183092);
 INSERT INTO cache_events(id,workspace,keys)
 VALUES(md5(random()::text || clock_timestamp()::text || txid_current()::text),NEW.workspace,
 ARRAY['project:' || NEW.project_id || ':gitlab']);
 DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1);
 RETURN NULL;
END;
$$;
CREATE TRIGGER gitlab_status AFTER INSERT OR UPDATE ON gitlab_runs FOR EACH ROW EXECUTE FUNCTION gitlab_changed();
CREATE TRIGGER gitlab_results AFTER INSERT OR UPDATE ON gitlab_reviews FOR EACH ROW EXECUTE FUNCTION gitlab_changed();
