-- Store query vectors only. Search results always come from the current index.
CREATE TABLE search_embedding_cache (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 profile TEXT NOT NULL,
 query_hash BYTEA NOT NULL CHECK(octet_length(query_hash)=32),
 embedding public.vector(1024) NOT NULL CHECK(public.vector_norm(embedding)>0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY(workspace,project_id,profile,query_hash),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);

-- Synchronous drafts must never promote or replace the latest background run.
CREATE TABLE sync_process_graph_cache (
 workspace TEXT NOT NULL,
 project_id TEXT NOT NULL,
 profile TEXT NOT NULL,
 snapshot_key TEXT NOT NULL,
 draft JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY(workspace,project_id,profile,snapshot_key),
 FOREIGN KEY(workspace,project_id) REFERENCES projects(workspace,id) ON DELETE CASCADE
);
