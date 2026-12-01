ALTER TABLE requirements ADD COLUMN identifier TEXT;

-- Archived requirements retain their identifiers until permanently deleted.
CREATE UNIQUE INDEX requirement_project_identifier
 ON requirements(workspace, project_id, identifier) WHERE identifier IS NOT NULL;

CREATE OR REPLACE VIEW active_requirements AS
 SELECT id, workspace, project_id, text, version, created_at, updated_at, identifier
 FROM requirements WHERE archived_at IS NULL;
