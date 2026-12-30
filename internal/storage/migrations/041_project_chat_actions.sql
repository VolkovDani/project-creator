-- Only validated actions and dependency metadata are stored here. Chat
-- history has an independent lifecycle and is never cleared with AI caches.
CREATE TABLE project_chat_action_cache (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 rights_revision BIGINT NOT NULL,
 fingerprint TEXT NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
 action JSONB NOT NULL,
 dependencies JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(workspace,project_id,actor_id,rights_revision,fingerprint),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
