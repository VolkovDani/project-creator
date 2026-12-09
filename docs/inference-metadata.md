# Managed inference request metadata

[Русская версия](inference-metadata.ru.md)

Project Creator adds three HTTP headers to managed inference requests, including
chat token counts made for the operation. Models Configurator sets the priority
for each category centrally. Project Creator omits `X-Request-Priority`.

| Header | Value |
| --- | --- |
| `X-Request-Source` | `project-creator` |
| `X-Request-Category` | One operation from the table below |
| `X-Request-Group` | 16 random bytes encoded as 32 lowercase hexadecimal characters |

The group carries no project, user, record or job identifier. It serves only
to correlate calls. Authorization, cache keys and provenance stay independent
of these headers. The first managed request binds the group to the configured
endpoint and full immutable model profile. A change is rejected before the next
request is sent. No alternative provider is selected on failure.

| Activity | Category | Calls in one group |
| --- | --- | --- |
| Explain a classification | `classification_explanation` | Missing axes and corrections for one explanation |
| Classify a record | `semantic_classification`, `representation_classification` | Both axes for one record |
| Summarize a requirement | `requirement_summary` | One summary and its corrections |
| Compare requirements | `requirement_analysis` | Final comparisons in one analysis run |
| Build a process or requirement graph | `process_graph` | Planning, all batches and any splits, including background runs |
| Suggest a definition | `glossary_definition` | One suggestion and its corrections |
| Draft or review a test case | `test_case_generation` for drafting, `assistant` for review | One request and its corrections |
| Check the impact of a change | `test_case_search`, `test_case_impact` | One group for embedding batches and a separate group for model reviews in the scan |
| Index a requirement | `requirement_indexing` for queued work, `reindexing` for manual indexing | All chunks in one indexing attempt |
| Search requirements | `semantic_search` | One search query |

A new execution starts a fresh group. Request retries within an execution keep
the same group. Analysis preparation reads existing indexes without a model call.
Pair preclassification uses direct Ollama. Neither step sends manager headers.

The [managed connection](adr/012-standalone-model-manager.md) requires a full
profile ID and a local HTTP base ending in `/v1` or `/v1/` on loopback,
`localhost` or the local `models-configurator` service (default HTTP port or
8317). Direct adapters and remote compatible endpoints receive no scheduling
headers, even if a remote model name resembles a manager profile.
