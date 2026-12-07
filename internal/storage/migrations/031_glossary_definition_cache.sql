CREATE TABLE glossary_definition_cache (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 requirement_id TEXT NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
 source_version INTEGER NOT NULL CHECK(source_version > 0),
 cache_key BYTEA NOT NULL CHECK(octet_length(cache_key) = 32),
 definition TEXT NOT NULL CHECK(definition <> ''),
 hypothesis BOOLEAN NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (workspace,project_id,requirement_id,source_version,cache_key),
 FOREIGN KEY (workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
CREATE INDEX glossary_definition_cache_project ON glossary_definition_cache(project_id);
