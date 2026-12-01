# Reviewing requirement classifications

[Русская версия](classification-review.ru.md)

Open **Classification** in the project navigation or expand **Classification** on a requirement card. Read the original text and check **Meaning** and **Form** separately. The class guide includes distinguishing features, examples and counterexamples for both axes.

Select **Review classification**, choose a value for each axis, then **Save classification**. Either axis can be **Undetermined**. Closing the dialog discards the selection. When the source text or decision changes while you are editing, check the current text before applying your selections to the new version. The card identifies the text version of a previous decision.

## Model evidence and manual decisions

The card displays the effective decision, its state, its source and the model name when recorded. Expand the alternatives to inspect the three highest-ranked alternatives per group and their uncalibrated model scores. Expand decision details for recorded model and prompt provenance. The review-only model can leave both axes undetermined and still provide alternatives. A record can also need review without alternatives, for example when its input exceeds the model limit.

An explicit rerun on a confirmed record keeps the user's decision. Open **Decision history** to compare later model evidence, earlier decisions, the source text version and the decision revision. Scroll to the end of the history or press **Load more** to see the next 10 decisions. With automatic classification disabled, manual review and history remain available.

## Explaining a classification

Open **Independent AI assessment** on the classification card. The section appears once the classifier has saved a proposed label or ranked alternatives for the current text version. A later manual confirmation or correction keeps it available. A manual decision alone, a queued or failed check, and a check that produced no labels or alternatives do not qualify.

Choose **Target meaning** and **Target form** independently, then select **Explain classification**. You can choose categories different from the saved labels. The server makes two sequential model calls and displays both results together. Each call receives the full original text, the criteria for its selected category, and the saved labels for its own axis. The full ranked alternatives are available on the classification card. For each criterion it finds, the model selects a numbered passage from that revision. The server displays the selected passage verbatim so you can check whether it supports the assessment. For example, a user story is assessed for role, action and value. Acceptance evidence is optional for that form. The result can include clarifying questions, suggested wording and limitations. To use a wording suggestion, copy it into the requirement editor, review it and save the edit yourself. Requesting an explanation changes neither the text nor the classification.

You can cancel a request. The server allows up to three minutes for both assessments. If the text, decision or model proposal changes, review the current card before requesting another assessment. After a text edit, the classifier must first produce a proposal for that version. If the model is busy, retry later.

PostgreSQL caches validated meaning and form assessments independently. Changing the target on one axis reuses a compatible result for the other. Reuse depends on the workspace, requirement, source and decision revisions, selected category on that axis, language, taxonomy and explanation model profile. Entries survive a restart and have no default expiry. The CLI can clear either axis, both classification axes or all registered AI cache sections. [Cache controls](setup-cli.en.md#clear-the-ai-cache)

Generated prose follows the selected interface language and can include Latin technical identifiers. If a managed chat response contains a letter from an unsupported script, the server can retry that axis once with stricter character restrictions. If the response exhausts its token budget, the retry can return a shorter assessment with evidence. Source passages are quoted verbatim, including any writing system used in the requirement.

The server uses the configured, digest-pinned local Ollama summary generator if available. Otherwise it uses the general generator. Direct connections support digest-pinned local Ollama. Through a local Models Configurator endpoint, explanations use the chat profile selected for generation, regardless of its adapter or hardware. If the profile uses a remote provider, the manager may send the source text to that provider according to its data-sharing configuration. The server sends each complete request to Models Configurator to count tokens and applies the active profile’s exact input limit. The profile supplies the response limit. With older managers that lack token counting, the runtime enforces the profile when it generates the answer. For user stories it checks the required role, action and value. The card reports an unavailable model, an oversized request, a rejected response, a timeout, a cancellation or a connection failure. The server can reuse a validated axis after a failure on the other axis if the source is still current. [Models Configurator setup](adr/012-standalone-model-manager.md#connect-a-compose-installation)

## Review queues

On the project classification page, filter by meaning, form and status. **Needs review** opens that queue. The group counts describe the whole project. Select a group to filter the records. Scroll to the end of the records or press **Load more** to append the next 20. Classification updates refresh individual visible cards and aggregate counts.

Use **Classify pending records** for existing records and **Retry failed classifications** to retry failures. The progress panel shows queued, running and failed counts. You can request or retry a single record from its classification card on this page. To confirm several saved model suggestions, select their checkboxes across the loaded records and choose **Confirm selected**. The checkbox appears for current suggestions with a known meaning and form. Review-only alternatives and partially undetermined decisions require individual review. Loading more records keeps the selection. Changing filters clears it. Before each save, the app checks the selected labels, source version and decision revision. The result lists each confirmed, changed or failed record.

[Classification rules](requirement-classification.md)
