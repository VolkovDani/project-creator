# Assistant action decoding

[Русская версия](project-chat-actions.ru.md)

The project chat decoder accepts exactly one JSON action: a tool selection,
a question or an answer with facts and separately labeled conclusions.
The same decoder handles normalized native tool calls. Tool names must be
registered in the supplied allowlist. The tool definitions also generate
the provider response schema.

Local validation rejects duplicate decoded keys, unknown or incorrectly
cased fields, invalid types, excessive nesting and oversized input. It never
repairs Markdown or dispatches a tool. Citation membership is checked
separately against the current run's evidence.

Run `go test ./internal/projectchat -run 'TestDecodeAction|TestActionSchema' -count=1`.
No model connection is enabled by the decoder.
