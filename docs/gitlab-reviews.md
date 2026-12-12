# Nightly GitLab issue reviews

[Русская версия](gitlab-reviews.ru.md) · [Application setup](../README.en.md)

Open **Analysis → GitLab issues** or follow the link from **Requirements**.
The header shows sources, schedule and the last run. Each issue shows potential
conflicts and questions before suggested rules. Conflicts remain visible even
when the issue yields no proposals.

## Token and permissions

Use a classic token with the [`read_api` scope](https://docs.gitlab.com/security/tokens/access_token_scopes/).
Separately verify that the token identity can view issues and discussions in
every selected project. Start with the [Guest role](https://docs.gitlab.com/user/permissions/)
for ordinary issues. For a private group, grant access to the group, epic and
linked projects. Visibility settings can restrict access further.
`read_repository` alone does not grant Issues API access. The integration
requires no write access, `api` scope or Maintainer role.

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
2. Copy the Project Creator project ID from `/projects/<id>/...`. Replace
   the sample values in your private `.env`. Each backend uses one HTTPS
   origin, token and shared schedule.

```dotenv
GITLAB_URL=https://gitlab.example.org
GITLAB_TOKEN=replace-with-read-api-token
PROJECT_CREATOR_GITLAB_PROJECTS='{"pc-project-id":["123","456","epic:20:3"],"another-pc-id":["789"]}'
PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=00:00
```

3. Use an HTTPS origin with an optional port and no path. JSON keys are local
   IDs. Values are lists of quoted numeric GitLab project IDs. In `epic:20:3`,
   20 is the group or subgroup ID and 3 is the epic IID. Only direct issues
   are included. Epic support requires the deprecated
   [Epic Issues API v4](https://docs.gitlab.com/api/epic_issues/) on Premium or Ultimate.
   If unavailable, list the desired projects separately.
4. For CLI installations, run `./project-creator up`. When running the server
   directly, supply the environment variables and restart it. Leaving
   `PROJECT_CREATOR_GITLAB_PROJECTS` unset disables the integration.
5. Enter `123#45` to check issue IID 45 in project 123. Click **Run now**.
   Leave the field blank for all bindings. Both modes also work with
   `PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=off`.

The check runs daily at **00:00 UTC** by default. To change the time, set
`PROJECT_CREATOR_GITLAB_NIGHTLY_CHECK_TIME_UTC=23:45` in `.env` and restart
the backend. Use `HH:MM` in UTC. The server time zone and daylight saving
changes do not affect the schedule. Keep the server running during the
scheduled minute. After downtime or interruption, run manually or wait for
the next night. Check the warning above the queue on failure.
Successful results persist individually.
A retry reuses them and processes remaining issues.

## Reviewing results

- Confirm the business requirement or business rule classification and choose
  **Set as effective revision** for the relevant version. Archived records and
  newer drafts are excluded. Extraction still works without effective versions.
- Open the issue or comment and the requirement revision. Compare both quotes,
  conditions and exceptions. A check can miss conflicts. The model may suggest
  a question for the author if evidence is insufficient.
- Edit and accept a proposal, link it to an unarchived requirement in the same
  project by full system ID, or reject it. Only acceptance creates a record.
  Classification and activation are separate actions. No comments are posted
  to GitLab.

## Access and cost

In the local single-user installation, only the installation owner's workspace
can access results. Bind only projects that the owner is allowed to see.
There is no per-user GitLab permission synchronization. The backend reads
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

Each full scan rereads the sources and discussions. Issues shared by several
bindings are analyzed once. The scan compares all effective rules in batches
of up to four. Allow for inference time and API limits on large projects.
An individual source that exceeds the context window causes an error.
The PostgreSQL cache accounts for access scope, inputs, model profile and prompt.
Entries persist indefinitely unless `PROJECT_CREATOR_AI_CACHE_TTL` is set.
The server command `clear-ai-cache --section gitlab-issues --project-id <id>`
counts matching entries. Add `--yes` to delete them. Report versions and human
decisions remain in the database. The queue displays the latest result per issue.
