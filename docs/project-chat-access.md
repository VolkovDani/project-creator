# Project chat access boundary

[Русская версия](project-chat-access.ru.md)

The project access gate is a server-side boundary for future chat source
adapters. An actor comes from the authenticated request context. The workspace
is taken from the authenticated workspace token, and gateway identity is
refreshed from the database for each decision. Local sessions require local
installation mode and a database without gateway users. Missing sessions never
grant local access.

`Authorize` checks the active project and the registered source kind. Built-in
kinds cover the project, requirements, glossary terms and test cases.
Resource IDs are checked within the workspace and project, and archived
requirements are unavailable. Additional source policies can enforce stricter
permissions. Collection readers must constrain their queries to the returned
scope and enforce any per-resource policy.

`Read` performs authorization and the trusted scoped read in one read-only
repeatable-read transaction. `Recheck` checks the owner, project, workspace,
rights revision and every retained resource before replay or delivery.
A rights revision change invalidates retained content even if the source remains
visible. Missing, archived and forbidden sources share one unavailable result.
Operational errors retain their identity through unwrapping without exposing
database details in their displayed message. Cancellation is preserved.

`Use` rechecks before and after asynchronous work and holds no transaction
during that work. Stage outputs privately until it succeeds. Record and recheck
all input dependencies, including those absent from final citations. A source
adapter remains responsible for its own additional restrictions and scoped
queries. No chat endpoint or model connection is enabled by this boundary.

Run the PostgreSQL integration tests with an isolated pgvector database:

```sh
TEST_DATABASE_URL='postgres://user:password@localhost:5432/testdb?sslmode=disable' \
  go test ./internal/projectaccess ./internal/api -run 'TestGate|TestIdentifyInstallsOnlyVerifiedProjectSessions' -count=1
```
