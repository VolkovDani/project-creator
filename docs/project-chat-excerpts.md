# Checked project chat excerpts

[Русская версия](project-chat-excerpts.ru.md)

The project chat boundary checks a retrieval hit against its supplied source
text. Bounds are half-open Unicode code-point offsets, as in `rag.Split`.
The quote must match the exact slice and contain a non-whitespace character.
Unicode, spaces and CRLF are preserved. Invalid identities, versions, UTF-8,
bounds or text produce an empty result.

The internal reference contains a link built from the project and requirement
IDs, version and bounds using the requirements route. The JSON projection
contains only `requirementId`, `version`, `start`, `end` and `text`.
The check establishes literal correspondence only. Callers must authorize
access and verify the source version before using or delivering a result.
This boundary does not enable chat or change ordinary search.

Run `go test ./internal/projectchat -run TestCheckedExcerpt -count=1` from the
repository root to verify the synthetic examples and chunk round trips.
