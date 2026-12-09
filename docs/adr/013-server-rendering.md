# ADR-013. Server-rendered project data and browser API

[Русская версия](013-server-rendering.ru.md)

[Architecture overview in Russian](../../ARCHITECTURE.md)

## Decision

The Next.js App Router renders the project list, project overview and first
page of active requirements on each request. Lists request at most 40 rows.
The layout and requirements page share one project lookup through React
`cache` within the request. The page checks project access before reading
requirements, including on direct RSC requests. Initial reads time out after
15 seconds per operation. An unavailable resource offers a local retry.
Client components handle editing, filters, virtual scrolling and diagrams.

The Go API remains responsible for authorization, validation and background
work. The server token selects one workspace per Next.js deployment.
An authenticated gateway must protect that entire deployment for network
use. Every admitted user shares the workspace. Separate private workspaces
need separate credentials and routing. See the [gateway setup](../development.md#nextjs-interface).

Next.js uses the generated typed documents with the internal Go `/graphql`
endpoint. The browser receives UI fields, opaque cursors and typed calls.
`frontend/ui-routes.json` explicitly allows each UI operation. Code generation
binds it to a fixed server document and generates client descriptors and
Server Actions. Reads after hydration use same-origin JSON POSTs to
`/api/ui/<feature>/<action>`. Mutations use Server Actions. Cancellable
requests and builds requiring the BFF CSRF header use the scoped POSTs,
because native actions cannot set that header or carry an AbortSignal.

Both paths check origin, enforce the BFF cookie/header pair when enabled,
reject extra variables and validate input against the generated SDL types.
Go receives the configured server credential. The UI gets structured field
errors or a generic failure. Private reads bypass shared caches.
`GET /api/health` checks Next.js independently. Operator commands and Compose
smoke tests send requests over stdin to a trusted process in the frontend
container. The former public `/api/graphql` proxy has been removed.

## Live data

For a request with `X-Project-Creator-Snapshot: 1`, Go records the latest
authorized event ID before resolving the query and returns it in
`X-Project-Creator-Event-ID`. Hydration seeds the local list and starts SSE
with that cursor in `Last-Event-ID`. A write during rendering may cause a
refresh. Missing, foreign or expired cursors trigger reconciliation.
Invalidations refresh affected data through the same server paths.
Session resets discard cached data and prevent old page snapshots from
seeding remounted components. AI work continues in Go across navigations.

## Local comparison on 2026-12-09

Medians in milliseconds from production builds of `7893d14` and the migration
in [#483](https://github.com/VolkovDani/project-creator/issues/483).
Each route had one warm-up and five fresh Chromium 159 contexts at 1440 × 1000.
A local Go fixture served one project and one requirement with 20 ms per
operation. These results exclude a real gateway, model inference and WAN latency.

| Metric, before → after | Projects | Overview | Requirements |
| --- | ---: | ---: | ---: |
| First byte | 2.3 → 27.1 | 8.7 → 28.2 | 5.0 → 47.4 |
| First frame with project name, goal or requirement | 99.7 → 49.8 | 118.9 → 52.1 | 169.6 → 78.5 |
| First SSE request from a mounted effect | 62.3 → 89.0 | 76.9 → 104.4 | 85.1 → 156.4 |
| Change event to visible update | 94.1 → 91.2 | 93.9 → 89.5 | 95.6 → 90.7 |
| Initial browser GraphQL requests | 1 → 0 | 1 → 0 | 6 → 0 |
| Initial scoped browser POSTs | 0 → 0 | 0 → 0 | 0 → 4 |
| Initial Go operations | 1 → 1 | 1 → 1 | 6 → 6 |

The HTML took longer to start, but the first useful content appeared earlier
and became readable with JavaScript disabled on all three routes. SSE startup
indicates when a client effect ran. It does not measure full hydration.
The requirements view still fetches summary counts, summary data, glossary
matches and classification after mounting. Neither build repeated a primary
initial read in this fixture. A targeted change caused 1, 1 and 6 Go reads
respectively. Replaying the same event ID caused no additional reads.
