# Reading a requirement passage

[Русская версия](project-chat-read.ru.md)

`ReadRequirement` reads the current active requirement in the authenticated
project scope. It returns an exact quote with a versioned reference and
half-open Unicode code-point offsets. It never reads revision history.
The maximum passage is 1,000 code points, matching `rag.MaxChunkRunes`.
Invalid or blank ranges are rejected without clamping.

The tool execution boundary can use `ReadRequirementForRun` to register a
successful observation in a run's `RunEvidence`. Repeated observations receive
the same server-issued ID within that run. Different runs have distinct IDs.
Failed and cancelled reads register nothing. Recheck source access before
using retained evidence.

Run `go test ./internal/projectchat -run TestReadRequirement -count=1` with
`TEST_DATABASE_URL` pointing to an isolated PostgreSQL database with pgvector
to exercise the integration scenario.
