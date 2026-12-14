CREATE TABLE classification_explanation_jobs (
 workspace TEXT NOT NULL,
 request_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 requirement_id TEXT NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
 request JSONB NOT NULL,
 fingerprint BYTEA NOT NULL,
 status TEXT NOT NULL DEFAULT 'pending',
 lease_until TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (workspace, request_id),
 FOREIGN KEY (workspace, project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
CREATE INDEX classification_explanation_queue ON classification_explanation_jobs(created_at) WHERE status='pending';
CREATE INDEX classification_explanation_recent ON classification_explanation_jobs(workspace,created_at);
