# Project chat action cache

[Русская версия](project-chat-cache.ru.md)

The action cache stores validated actions and dependency metadata in
PostgreSQL. Its versioned fingerprint includes the authenticated scope and
rights revision, effective permissions, provider and model revision, protocol,
prompt and schema versions, tool definitions, generation settings, ordered
messages and all evidence bindings. Credentials and transient headers are
outside the input contract.

A lookup reauthorizes the project, resolves every input dependency against
current active sources, and validates the stored action with the current
allowlist and evidence. Changed sources miss. Lost access denies the lookup.
Corrupt or expired entries miss. A cached tool selection still requires a
fresh authorized tool read.

Pass the configured `AICacheTTL` to `NewActionCache`. Zero retains entries
indefinitely; the server's `PROJECT_CREATOR_AI_CACHE_TTL` configuration supplies
the optional duration. The caller must preserve the complete input evidence
bindings when constructing the fingerprint. No provider or chat endpoint is
enabled by the cache.

`clear-ai-cache --section project-chat-actions` and `--group project-chat`
support `--project-id` and `--yes`. `--all` includes the section. Chat history
has a separate lifecycle.

Run `go test ./internal/projectchat ./cmd/server -run 'TestActionFingerprint|TestActionCachePostgres|TestClearAICacheKeepsPreview' -count=1`
with `TEST_DATABASE_URL` set to an isolated PostgreSQL database with pgvector
for the persistence and CLI tests.
