-- Store UI bindings separately from operator-provided defaults. The origin
-- prevents a host change from silently authorizing a different repository.
CREATE TABLE gitlab_sources (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL, origin TEXT NOT NULL,
 source TEXT NOT NULL, name TEXT NOT NULL, url TEXT NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT true, added BOOLEAN NOT NULL DEFAULT false, grants JSONB NOT NULL DEFAULT '{}',
 PRIMARY KEY(workspace, project_id, origin, source),
 FOREIGN KEY(workspace, project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);

CREATE TRIGGER gitlab_binding_change AFTER INSERT OR UPDATE ON gitlab_sources
 FOR EACH ROW EXECUTE FUNCTION gitlab_changed();

CREATE TRIGGER project_active BEFORE INSERT OR UPDATE OF enabled ON gitlab_sources
 FOR EACH ROW EXECUTE FUNCTION check_project_active();

-- Leaving and rejoining a project cannot restore a past source grant.
CREATE FUNCTION gitlab_forget_member() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
 UPDATE gitlab_sources SET grants=grants - OLD.login
 WHERE workspace=OLD.workspace AND project_id=OLD.project_id AND grants ? OLD.login;
 RETURN NULL;
END;
$$;
CREATE TRIGGER gitlab_forget_member AFTER DELETE ON project_members
 FOR EACH ROW EXECUTE FUNCTION gitlab_forget_member();
