# Project glossary

[Русская версия](project-glossary.ru.md)

Open **Project glossary** to create, search, change or delete confirmed concepts for the current project. A concept has a canonical name, definition, usage context and variants (abbreviations, synonyms and alternative spellings). Select text in an expanded original requirement to start a new entry or attach the selection to an existing concept. The editor records the source requirement and its version. Edits use the concept version to detect conflicts.

Select a row under **Confirmed concepts** to open its details beside the list. On narrow screens, the details fill the screen and **Back to glossary** returns to the selected row. Use **Edit concept** to change the entry. Each variant has one table row with its name, type and remove button. Choose **Add variant** for another row, then **Confirm and save** to apply the changes.

## Russian word forms

Open a concept to see **Word forms in requirements**. With no setup, the glossary adds forms observed in active requirements when a supported rule gives one reading. For example, «генеральному подрядчику» and «генеральными подрядчиками» belong to «генеральный подрядчик». Add «генподрядчик» as an explicit synonym to recognize «генподрядчику». The standalone «подрядчик» and the initials «ГП» do not follow from the longer phrase.

The local rules cover selected Russian nouns, adjective and noun agreement and some fixed dependents such as «акт приёмки». They handle «заявка → заявок» and «гражданин → гражданам». Coverage is limited to one or two words. Rules can miss irregular forms or overlook ambiguity. No language model or external dictionary is used for discovery.

- **Added automatically** shows the rule and the source. **Exclude form** removes an incorrect link from glossary search and mentions. Reset the decision to restore the default.
- In the review list, a derived role such as «пользовательница» needs a decision. Linking or excluding it covers its other inflections in this project, including future occurrences.
- For a homonym or multiple candidate concepts, choose a meaning or exclude it at the specific occurrence. In «марки стали стали доступны», only the first «стали» refers to steel. A decision about it does not apply to a new source revision. To undo a decision, open the target concept and reset it.

These forms are indexed separately from the 24 manually entered variants. Saving a requirement updates its index in the same transaction. Changing names or variants rebuilds the project index. Existing sources without an index are scanned on read. Only forms with current active evidence appear. Decisions persist across restarts. Neither automatic links nor review actions edit source text, change the concept revision, or supply additional context to summaries, process graphs or pair comparisons.

## Abbreviations and sources

The glossary detects initials in parentheses when they match the last words of the preceding name in order. It also suggests unknown standalone abbreviations of 2–8 uppercase letters. Each expansion is a separate finding. A standalone occurrence remains separate when its meaning is unknown. Choose the abbreviation to enter a name or link it to an existing concept.

Each finding groups repeated occurrences before pagination. Expand **Other mentions** to see additional excerpts, including distinct positions in one requirement. Each excerpt shows up to 60 characters on either side. Its edges fade where the source continues. **Open in text** highlights the exact occurrence in its source revision, including after an emoji. An older revision opens read-only with a link to the current text. An unavailable revision never highlights another version. Scroll or choose **Load more** for the next page of 20 concepts, findings or occurrences.

In the candidate editor, choose **Generate definition** to request a draft from the model configured for requirement summaries. Both direct Ollama and a chat profile selected in Models Configurator support this action. The editor highlights the abbreviation in its excerpt. The model receives the full source requirement, so it can use a role explained elsewhere in the text even when the full name is unknown. If the model supplies a supporting quotation, the server checks that it covers the selected occurrence, allowing whitespace differences. If the quotation is missing or points elsewhere, the model gets one more attempt to describe the term from its own line of text, so adjacent list entries do not supply its meaning. The editor labels this draft **AI hypothesis**. If both attempts yield no usable description, the editor reports insufficient context.

Choose **Copy** to copy just the draft text. If the browser blocks clipboard access, the editor selects the text for manual copying. Choose **Apply** to put the draft in the definition field, then edit and save it when ready. Generating again preserves the definition you have typed. A repeat request for the same project, source version, selection, name hint and generation profile reuses the validated draft. If the source version changes, reopen the candidate from the refreshed list. If the configured model is unavailable or the full requirement exceeds the model input budget, you can still enter the definition manually.

In an original requirement, matching uses Unicode letters, combining marks, digits and underscores as word characters and prefers the longest whole spelling. Hover over a highlighted spelling or focus it to see its definitions beside the text. Click or tap to pin the tooltip and access editing for a particular meaning. Press Escape to dismiss it. Copying the original preserves its text.

The local summary worker receives matching confirmed definitions with term IDs and revisions, bounded to approximately 3 KiB of JSON. Ambiguous names carry an ambiguity marker. Glossary changes invalidate affected current-version summaries and fence in-flight results. A configured worker regenerates them asynchronously. Cancellation stays effective. The canonical requirement, its version and the embedding index are preserved.

Choose **View mentions** on a term to see current project requirements that
match its name, variants, or automatic and manually linked forms. Select
a requirement to open its card. Each matching requirement appears once. Scroll within the mentions dialog or press **Load more** to see additional matches.

Requirements, search, indexing and pair analysis open the glossary dialog from
a text selection. Use **New concept** on the project glossary page for manual entry. Source selections retain the displayed requirement
version. Selections from generated previews and explanations prefill only the name.

In pair analysis, the saved model explanation highlights names and variants from the current project glossary. Hover over a match or focus it to read its definition. Editing the glossary updates the highlights in earlier results without rerunning the analysis. The source requirements in each pair use the text and version saved with the run.

Ready previews use the same inline highlight and dotted underline as the original for matches from the current project glossary. Highlighting works with previously saved previews and requires no generation.

Highlighted texts receive match ranges and term IDs. When a text is displayed, the browser fetches missing definitions in batches and reuses them across texts in the same project. Opening a collapsed original starts its lookup. Glossary changes refresh displayed matches and definitions.
