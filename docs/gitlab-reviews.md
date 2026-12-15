# Nightly GitLab issue reviews

[Русская версия](gitlab-reviews.ru.md) · [Application setup](../README.en.md)

Open **Analysis → GitLab issues** or follow the link from **Requirements**.
Search the review list by title, project path or issue number and filter it
by result. Select an issue to see conflicts, questions and proposals together.
On a narrow screen, **All issues** returns to the list. Each conflict links
both the GitLab quote and the effective revision, even without proposals.

## Token and permissions

Use a classic token with the [`read_api` scope](https://docs.gitlab.com/security/tokens/access_token_scopes/).
Separately verify that the token identity can view issues and discussions in
every selected project. Start with the [Guest role](https://docs.gitlab.com/user/permissions/)
for ordinary issues. For a private group, grant access to the group, epic and
linked projects. Visibility settings can restrict access further.
`read_repository` alone does not grant Issues API access. Reviews and comment
previews need only the read credential `GITLAB_TOKEN`.

To enable posting, set a **different** `GITLAB_WRITE_TOKEN` with the
[`api` scope](https://docs.gitlab.com/security/tokens/access_token_scopes/).
Its identity must be able to read the issue and its [notes](https://docs.gitlab.com/api/notes/),
add comments and edit its own comments. Limit this credential to the projects
where posting is intended. Keep the same author when rotating the write token.
If you leave it unset, no publication button appears. Scheduled and manual
checks use only the read token.

| Sources | How to limit access |
| --- | --- |
| One project | [Project Access Token](https://docs.gitlab.com/user/project/settings/project_access_tokens/) for that project |
| Projects or epics in the same hierarchy | [Group Access Token](https://docs.gitlab.com/user/group/settings/group_access_tokens/) for the narrowest common group |
| Separate groups or no group tokens | Personal Access Token for a dedicated account with access only to the intended sources |

On GitLab.com, group and project access tokens require Premium or Ultimate.
Set an expiry date and keep the token in the private backend environment.
Keep rendered Compose configuration out of reports. To rotate the token,
replace it, recreate the backend, verify read access and revoke the old token.

## Setup

1. Select a local generator. Use direct Ollama with a pinned digest or a
   local Models Configurator chat profile prefixed with `ollama.`, `vllm.`
   or `openvino-npu.`. Verify that the profile itself targets a trusted
   local server. There is no cloud fallback.
2. Set one trusted HTTPS origin and the read token in the private backend
   environment. All projects use the same schedule. The last two lines
   are optional.

```dotenv
GITLAB_URL=https://gitlab.example.org
GITLAB_TOKEN=replace-with-read-api-token
PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=00:00
# PROJECT_CREATOR_GITLAB_PROJECTS='{"pc-project-id":["123","456","epic:20:3"]}'
# GITLAB_WRITE_TOKEN=replace-with-separate-api-token
```

3. Use only a host and optional port in `GITLAB_URL`. Run
   `./project-creator up` for CLI installations or restart the backend.
4. In **Sources**, paste a project URL such as
   `https://gitlab.example.org/shop/checkout` or a group or subgroup epic
   URL such as `https://gitlab.example.org/groups/shop/web/-/epics/3`.
   Click **Connect**. Numeric IDs work too. Use **Test access** to recheck
   the connection. Disconnecting clears the source grants, leaves GitLab
   unchanged and hides reports unless another allowed binding covers them.
5. Click **Run now**. Search by title or `#45`, filter by source, then
   **Check selected** (up to 100 issues). To **Check all sources**, clear
   filters, search text and selections. Both work with
   `PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=off`.

The optional JSON mapping uses local project IDs from `/projects/<id>/...`
and lists of GitLab project IDs. In `epic:20:3`, 20 is the group or subgroup ID
and 3 the epic IID. A UI disconnect overrides an environment binding until
the source is connected again. Bindings added through the UI persist in
PostgreSQL for that origin. Only direct epic issues are included.
[The Epic Issues API v4](https://docs.gitlab.com/api/epic_issues/) is deprecated
and requires Premium or Ultimate. If unavailable, connect projects individually.

The check runs daily at **00:00 UTC** by default. To change the time, set
`PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=23:45` in `.env` and restart
the backend. Use `HH:MM` in UTC. The server time zone and daylight saving
changes do not affect the schedule. Keep the server running during the
scheduled minute. After downtime or interruption, run manually or wait for
the next night. Check the warning above the queue on failure.
Successful results persist individually.
A retry reuses them and processes remaining issues.

## Review language

GitLab reviews share `PROJECT_CREATOR_SUMMARY_LANGUAGES` with
[requirement summaries](requirement-analysis.md), even if automatic summaries
are disabled. The default is `ru,en`. The model uses the issue language for
proposals, conflict explanations and questions when allowed. Otherwise it uses
the first language after sorting and deduplicating the codes. Set
`PROJECT_CREATOR_SUMMARY_LANGUAGES=ru` for Russian reviews of all issues.
Quotes and identifiers stay in their original form.

The backend checks the alphabet of generated text and allows one retry before
rejecting the result. This check cannot reliably distinguish languages that
share an alphabet. After changing the setting, restart the backend and rerun
the check or wait for the next scheduled run. The language list is part of
the cache key. Existing reports remain visible until a successful check.
Translated proposals may need a new review because their text has changed.

## Reviewing results

- Confirm the business requirement or business rule classification and choose
  **Set as effective revision** for the relevant version. Archived records and
  newer drafts are excluded. Extraction still works without effective versions.
- Open the issue or comment and the requirement revision. Compare both quotes,
  conditions and exceptions. A check can miss conflicts. The model may suggest
  a question for the author if evidence is insufficient.
- Edit and accept a proposal, link it to an unarchived requirement in the same
  project by full system ID, or reject it. Only acceptance creates a record.
  Classification and activation are separate actions.
- For a potential conflict, **Prepare comment** opens an editable draft.
  Review the audience and remove sensitive details before selecting **Preview**
  and **Publish to GitLab**. This action is independent of proposal decisions.
  Wait for any running project check to finish before publishing. You can
  still revoke access to a source while a check runs.
  The integration records the note ID and excludes its own note from analysis.
  After a new check, **Update comment** edits the same note on confirmation.
  Unchanged text is not posted again. If a response was lost, retrying looks
  for the integration author's hidden marker. If the note cannot be identified,
  publication stays blocked to prevent a duplicate. Check the original issue
  and the write credential before retrying.

## Access and cost

Use [gateway mode](project-access.md) for multiple users. Project Creator
checks the verified project role and source grant. It does not synchronize
individual GitLab memberships. Grant access only to authorized participants.

| Role | Access to GitLab in Project Creator |
| --- | --- |
| Local installation owner or system administrator | Connect new sources on the trusted host and manage existing bindings |
| Project administrator | View all bound sources, test and disconnect them, grant access, run checks, review proposals and confirm comments |
| Editor | No access by default. **Sources → Access** can grant **View only** or **Review proposals** per source |
| Viewer | No access by default. Only **View only** can be granted |

Leaving the project clears individual grants. Archived projects are read-only.
An accepted requirement is project content visible under the project's own
permissions. Check that audience before accepting the text.

The backend reads
[issues](https://docs.gitlab.com/api/issues/) and
[discussions](https://docs.gitlab.com/api/discussions/) via GET with a
`PRIVATE-TOKEN` header. The direct HTTPS client rejects redirects. During a
local redirect test, `glab` 1.124.0 forwarded a dummy token to another host.

The scan includes open and closed issues, titles, descriptions, labels and
thread replies. Confidential issues, system and internal notes are excluded.
If visibility is unclear, the backend checks the [note](https://docs.gitlab.com/api/notes/)
separately. If verification fails, the issue is skipped with an error.
The server rereads the source before displaying a result or recording a
decision. Outdated or inaccessible results are hidden. Rerun after source edits.

The picker reads issue headers without discussions on each search or page.
Each full scan rereads the sources and discussions. Issues shared by several
bindings are analyzed once. The scan compares all effective rules in batches
of up to four. Allow for inference time and API limits on large projects.
An individual source that exceeds the context window causes an error.
The PostgreSQL cache accounts for access scope, inputs, model profile and prompt.
Entries persist indefinitely unless `PROJECT_CREATOR_AI_CACHE_TTL` is set.
The server command `clear-ai-cache --section gitlab-issues --project-id <id>`
counts matching entries. Add `--yes` to delete them. Report versions and human
decisions remain in the database. The queue displays the latest result per issue.
