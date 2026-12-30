# Validating assistant answers

[Русская версия](project-chat-answers.ru.md)

`ValidateAnswer` resolves every fact's evidence IDs against the current run's
authorized observations. Missing, stale, unavailable or malformed evidence
invalidates the entire answer. References and quotes come from the registry.
The validator returns a copy and labels the result as a proposal.

Conclusions remain separate interpretations. A conclusion-only answer can
express insufficient evidence without inventing a fact. A matching evidence ID
establishes provenance, not semantic entailment. The caller must recheck source
access and currency before supplying evidence or delivering a retained answer.

Run `go test ./internal/projectchat -run TestValidate -count=1`.
