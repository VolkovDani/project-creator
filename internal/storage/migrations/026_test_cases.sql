CREATE UNIQUE INDEX requirements_project_id ON requirements(workspace, project_id, id);

CREATE TABLE requirement_effective_revisions (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 requirement_id TEXT PRIMARY KEY,
 version INTEGER NOT NULL,
 classification_revision INTEGER NOT NULL,
 activation_revision INTEGER NOT NULL CHECK (activation_revision > 0),
 FOREIGN KEY(workspace, project_id, requirement_id) REFERENCES requirements(workspace, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY(requirement_id, version) REFERENCES requirement_text_revisions(requirement_id, version) ON DELETE CASCADE,
 FOREIGN KEY(requirement_id, classification_revision) REFERENCES requirement_classifications(requirement_id, revision) ON DELETE CASCADE
);

CREATE TABLE requirement_effective_revision_history (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 requirement_id TEXT NOT NULL,
 activation_revision INTEGER NOT NULL CHECK (activation_revision > 0),
 version INTEGER NOT NULL,
 classification_revision INTEGER NOT NULL,
 previous_version INTEGER,
 previous_classification_revision INTEGER,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace, project_id, requirement_id, activation_revision),
 FOREIGN KEY(workspace, project_id, requirement_id) REFERENCES requirements(workspace, project_id, id) ON DELETE CASCADE,
 FOREIGN KEY(requirement_id, version) REFERENCES requirement_text_revisions(requirement_id, version) ON DELETE CASCADE,
 FOREIGN KEY(requirement_id, classification_revision) REFERENCES requirement_classifications(requirement_id, revision) ON DELETE CASCADE,
 CHECK ((previous_version IS NULL) = (previous_classification_revision IS NULL))
);

CREATE TABLE test_cases (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision > 0),
 title TEXT NOT NULL,
 product_role TEXT NOT NULL,
 initial_state TEXT NOT NULL,
 preconditions TEXT NOT NULL,
 steps JSONB NOT NULL CHECK (jsonb_typeof(steps) = 'array'),
 pass_criteria JSONB NOT NULL CHECK (jsonb_typeof(pass_criteria) = 'array'),
 PRIMARY KEY(workspace, project_id, id),
 FOREIGN KEY(workspace, project_id) REFERENCES projects(workspace, id) ON DELETE CASCADE
);

-- Source identifiers can outlive a requirement's explicit permanent deletion.
-- No source wording is copied into these links.
CREATE TABLE test_case_coverage (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 case_id TEXT NOT NULL,
 requirement_id TEXT NOT NULL,
 version INTEGER,
 start_offset INTEGER,
 end_offset INTEGER,
 PRIMARY KEY(workspace, project_id, case_id, requirement_id),
 FOREIGN KEY(workspace, project_id, case_id) REFERENCES test_cases(workspace, project_id, id) ON DELETE CASCADE,
 CHECK ((version IS NULL AND start_offset IS NULL AND end_offset IS NULL) OR
        (version IS NOT NULL AND version > 0 AND start_offset IS NOT NULL AND start_offset >= 0
         AND end_offset IS NOT NULL AND end_offset > start_offset))
);
CREATE INDEX test_case_coverage_requirement ON test_case_coverage(workspace, project_id, requirement_id, case_id);

CREATE FUNCTION record_test_case_change() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
 ws TEXT;
 project TEXT;
BEGIN
 PERFORM pg_advisory_xact_lock(724183092);
 IF TG_OP = 'DELETE' THEN ws := OLD.workspace; project := OLD.project_id;
 ELSE ws := NEW.workspace; project := NEW.project_id; END IF;
 INSERT INTO cache_events(id, workspace, keys)
 VALUES(md5(random()::text || clock_timestamp()::text || txid_current()::text), ws,
 ARRAY['project:' || project || ':test-cases']);
 DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1);
 RETURN NULL;
END;
$$;
CREATE TRIGGER test_cases_cache_event AFTER INSERT OR UPDATE OR DELETE ON test_cases
 FOR EACH ROW EXECUTE FUNCTION record_test_case_change();
CREATE TRIGGER effective_revisions_cache_event AFTER INSERT OR UPDATE OR DELETE ON requirement_effective_revisions
 FOR EACH ROW EXECUTE FUNCTION record_test_case_change();
