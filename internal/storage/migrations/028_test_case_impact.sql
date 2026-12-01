CREATE UNIQUE INDEX requirement_effective_revisions_scope ON requirement_effective_revisions(workspace, project_id, requirement_id);

CREATE TABLE test_case_impact_reports (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 id TEXT NOT NULL,
 requirement_id TEXT NOT NULL,
 activation_revision INTEGER NOT NULL,
 summary JSONB NOT NULL,
 cache_key TEXT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace, project_id, id),
 UNIQUE(workspace, project_id, cache_key),
 FOREIGN KEY(workspace, project_id, requirement_id) REFERENCES requirement_effective_revisions(workspace,project_id,requirement_id) ON DELETE CASCADE
);

CREATE TABLE test_case_impact_edits (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 report_id TEXT NOT NULL,
 id TEXT NOT NULL,
 case_id TEXT NOT NULL,
 pending_case_revision INTEGER NOT NULL CHECK (pending_case_revision > 0),
 field_id TEXT NOT NULL,
 position INTEGER NOT NULL CHECK (position >= 0),
 proposal JSONB NOT NULL,
 decision TEXT CHECK (decision IN ('approve','reject')),
 decided_at TIMESTAMPTZ,
 PRIMARY KEY(workspace, project_id, report_id, id),
 UNIQUE(workspace, project_id, report_id, case_id, field_id),
 UNIQUE(workspace, project_id, report_id, position),
 FOREIGN KEY(workspace, project_id, report_id) REFERENCES test_case_impact_reports(workspace,project_id,id) ON DELETE CASCADE
);

CREATE TABLE test_case_impact_embeddings (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 profile TEXT NOT NULL,
 text_hash TEXT NOT NULL,
 embedding BYTEA NOT NULL CHECK (octet_length(embedding)=4096),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace,project_id,profile,text_hash),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
