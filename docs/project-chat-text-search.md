# Project chat text search

[Русская версия](project-chat-text-search.ru.md)

Text search accepts a query and an optional cursor. The server supplies the
authenticated project scope. Queries are trimmed, must be nonblank valid UTF-8
and may contain up to 2,000 Unicode code points. The input parser rejects
unknown, duplicate and incorrectly cased fields.

Search uses the same literal case-insensitive matching and creation-key/ID
ordering as the requirements connection. It searches active requirement text,
ID and identifier. The server returns at most 40 references per page.
References contain only `kind`, `id`, `version` and `url`. The page contains
`items`, `nextCursor` and `partial`. The cursor is null on the last page.
Pagination does not imply incomplete source coverage.

Cursors are bound to the workspace, project, exact trimmed query, owner and
rights revision. The anchor must still be an active match. Access is checked
before reading and again before delivery. A cursor never grants access.
Ordinary GraphQL connections retain their existing archive and cursor behavior.

Run `go test ./internal/projectchat ./internal/requirementsearch -run 'TestTextSearch|TestSelection' -count=1`.
Set `TEST_DATABASE_URL` to an isolated PostgreSQL database with pgvector for
the integration tests. The GraphQL compatibility tests are in
`internal/api/requirement_search_connection_test.go`.
