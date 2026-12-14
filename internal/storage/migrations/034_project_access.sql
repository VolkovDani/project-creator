CREATE TABLE access_users (
 workspace TEXT NOT NULL CHECK (workspace <> ''),
 login TEXT NOT NULL CHECK (login ~ '^[a-z0-9][a-z0-9._@-]{0,127}$'),
 can_create BOOLEAN NOT NULL DEFAULT false,
 PRIMARY KEY (workspace,login)
);

-- Existing projects have no implicit members. Only system administrators
-- can assign their first explicit project administrator.
CREATE TABLE project_members (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 login TEXT NOT NULL,
 role TEXT NOT NULL CHECK (role IN ('viewer','editor','admin')),
 PRIMARY KEY (workspace,project_id,login),
 FOREIGN KEY (workspace,project_id) REFERENCES projects(workspace,id),
 FOREIGN KEY (workspace,login) REFERENCES access_users(workspace,login)
);
CREATE INDEX project_members_by_user ON project_members(workspace,login);

CREATE TABLE access_audit (
 id BIGSERIAL PRIMARY KEY,
 workspace TEXT NOT NULL,
 actor TEXT NOT NULL,
 login TEXT NOT NULL,
 project_id TEXT,
 action TEXT NOT NULL CHECK (action IN ('register','creation','creator','role','leave','archive','restore')),
 previous_value TEXT NOT NULL,
 new_value TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX access_audit_scope ON access_audit(workspace,id);
CREATE INDEX access_audit_project ON access_audit(workspace,project_id,id);
CREATE INDEX access_audit_revision ON access_audit(workspace,id) WHERE action <> 'register';

-- One invalidation per committed change set, even for a bulk role transfer.
CREATE FUNCTION access_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
 tag TEXT := CASE WHEN NEW.action = 'register' THEN 'directory' ELSE 'access' END;
BEGIN
 PERFORM pg_advisory_xact_lock(724183092);
 INSERT INTO cache_events(id,workspace,keys)
 VALUES(md5(json_build_array(tag,txid_current(),NEW.workspace)::text),NEW.workspace,ARRAY[tag])
 ON CONFLICT (id) DO NOTHING;
 IF FOUND THEN
  DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1);
 END IF;
 RETURN NULL;
END;
$$;
CREATE TRIGGER access_invalidate AFTER INSERT ON access_audit FOR EACH ROW EXECUTE FUNCTION access_changed();
