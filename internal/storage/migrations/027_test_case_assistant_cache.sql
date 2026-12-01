CREATE TABLE test_case_assistant_cache (
  workspace TEXT NOT NULL,
  project_id TEXT NOT NULL,
  cache_key TEXT NOT NULL,
  result JSONB NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (workspace, project_id, cache_key),
  FOREIGN KEY (workspace, project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
