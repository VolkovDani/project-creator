# Project chat semantic search

[Русская версия](project-chat-search.ru.md)

The server-side `SemanticSearch` boundary accepts a trusted project scope and
a query of up to 2,000 Unicode code points with a limit of 1–20. The model-facing
input contains only `query` and `limit`. The server supplies the scope and
configured embedding profile. Search uses the existing RAG service.

Access is checked before retrieval and again before returning results.
Retrieved text and versions must match the current active requirement in the
authorized project. Invalid, foreign or superseded hits are omitted and mark
the page partial. A page is also partial when index coverage is incomplete.
An empty, fully indexed result means only that this search retrieved no hits.
Ranking scores do not establish factual confidence.

The JSON response contains `items`, `nextCursor` and `partial`. Each item has
only `requirementId`, `version`, `start`, `end` and `text`. The cursor is
null because this bounded search has no continuation. Disabled, busy, inactive
profile and operational failures return errors. A changed access scope or
profile discards the page.

This boundary does not enable a chat endpoint or a model tool. Search reuses the RAG query vector across restarts. Each call retrieves current evidence and rechecks access, even on a cache hit.

Run `go test ./internal/projectchat -run TestSemanticSearch -count=1` for
deterministic tests. Set `TEST_DATABASE_URL` to an isolated PostgreSQL database
with pgvector to include the integration test.
