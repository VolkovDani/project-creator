-- Keep one GitLab note per local project and remote issue across review snapshots.
-- Save the opaque marker before POST so a lost response can be reconciled.
CREATE TABLE gitlab_comments (
 workspace TEXT NOT NULL, project_id TEXT NOT NULL, origin TEXT NOT NULL, issue TEXT NOT NULL,
 marker TEXT NOT NULL UNIQUE, note_id BIGINT CHECK(note_id > 0),
 body TEXT NOT NULL DEFAULT '', pending_hash TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(workspace,project_id,origin,issue),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);

CREATE INDEX gitlab_comment_sources ON gitlab_comments(origin,issue);
CREATE TRIGGER gitlab_comment_change AFTER UPDATE OF note_id,body ON gitlab_comments
 FOR EACH ROW WHEN (OLD.note_id IS DISTINCT FROM NEW.note_id OR OLD.body IS DISTINCT FROM NEW.body)
 EXECUTE FUNCTION gitlab_changed();
