# Project access and archiving

[Русская версия](project-access.ru.md) · [Issue #452](https://github.com/VolkovDani/project-creator/issues/452) · [Agreed decisions in the Wiki](https://github.com/VolkovDani/project-creator/wiki/Access-Decisions-452)

Use `local` for one trusted operator. It is the default when
`PROJECT_CREATOR_AUTH_MODE` is unset. Anyone who can reach that web interface
has access to all projects. For several users, select `gateway` and route all
traffic through an authentication gateway that you control.

**Plan the switch before the first sign-in.** Once any gateway user is registered,
the backend refuses to start in local mode with that database. Keep gateway
mode enabled to retain the current data. A pre-switch backup contains only
the data present when it was taken.

## Prepare the deployment

1. [Back up PostgreSQL](compose.md) and record the Compose project name, file
   overrides and private environment used by the running installation.
   Stop the old frontend and backend before switching. Keep the database volume.
2. Restrict access to the frontend to the trusted gateway. Keep the Go API
   private. The default Compose file binds the frontend to
   `127.0.0.1:${APP_PORT:-3000}` and leaves backend port 8080 unpublished.
   Account for other processes and users on the same host.
3. At the gateway, authenticate the user, strip incoming identity and secret
   headers, then set exactly one verified login and, if configured, one secret.
   Do this for page requests, Next.js actions, UI requests and `/api/events`.
   Forward `Last-Event-ID`, disable stream buffering and set the proxy idle
   timeout above the 15-second heartbeat. Block accounts and terminate their
   active sessions at the gateway.
4. Add the following settings to the private Compose `.env`. Replace the
   illustrative logins with real administrator logins. Keep the existing
   database settings and private `PROJECT_CREATOR_TOKEN` of at least 32
   characters. The Next.js server uses that bearer token for the Go API.

```dotenv
PROJECT_CREATOR_AUTH_MODE=gateway
PROJECT_CREATOR_ADMIN_USER_IDS=admin.one,admin.two
PROJECT_CREATOR_USER_ID_HEADER=X-User-ID
PROJECT_CREATOR_GATEWAY_SECRET_HEADER=X-Gateway-Secret
PROJECT_CREATOR_GATEWAY_SECRET=
PROJECT_CREATOR_MCP_TOKEN=
```

The mode, both header names, optional gateway secret and workspace token must
match on the frontend server and backend. The comma-separated administrator list and
MCP token belong only on the backend. Use distinct header names. The defaults above
apply when the header variables are empty. A nonempty gateway secret must
match on every user request. Use printable ASCII without spaces or commas.
Keep credentials out of browser code, logs, URLs and version control.
Even with a secret, prevent direct access and replace client-supplied headers.

## Start and verify the installation

1. Rebuild and recreate both services with the original Compose options, for
   example `docker compose up -d --build --wait backend frontend`. Startup
   applies migrations 034 and 035. Check `docker compose ps` and backend logs
   if startup fails. Gateway mode requires at least one valid administrator
   login. Invalid mode, conflicting headers or invalid settings can stop startup.
   The frontend probe `GET /api/health` checks the web service. The private
   backend probe `GET /healthz` requires the workspace bearer token and checks
   database access. Neither probe registers a user.
2. Sign in through the gateway as an administrator. Verify the login and
   administrator status in the top-right menu. Test with a separate ordinary
   account before admitting other users. Its initial project list should be
   empty. Grant it a viewer role on a sample project, verify that it can read
   but cannot edit, then revoke access and check the open page updates.

The private API returns HTTP 401 for a missing or invalid login or a
missing or incorrect required secret. An unavailable project link reveals neither the project name nor its
members. If the interface is empty, copy the login shown and contact an
administrator. Editing `PROJECT_CREATOR_ADMIN_USER_IDS` takes effect when the
backend is recreated. Removing a login there preserves its explicit project
roles and any separately granted creation permission.

## Assign access

An ordinary user account starts without access to any projects.
The first authenticated application request registers the login in the
workspace. Only the login is stored as profile data. Logins use 1–128 ASCII
characters, start with a letter or digit and may also contain `.`, `_`, `@`
and `-`. Case variants identify the same lowercase login. Keep gateway logins
unique and stable. Reassigning an old login would transfer its existing grants.

| Role | Permissions in an active project |
| --- | --- |
| Viewer | Read content, history and results, search requirements. |
| Editor | Viewer rights plus requirement changes, glossary and test case edits, classification decisions and analysis controls. |
| Project administrator | Editor rights plus manual indexing, project details, membership, project audit, archive and restore. |
| System administrator | Full access across projects, project creation, global creation grants, access matrix, system audit and installation settings such as model token limits. |

- **User menu → Administration** opens system administration even before any
  project exists. In **Registered users**, grant or revoke project creation.
  It is off by default for ordinary logins. The creator receives an explicit
  administrator role in the new project. Revoking creation leaves roles intact.
- **Technical section → Administration → Project members** lets project administrators
  search all registered workspace logins and manage roles for that project.
  System administrators appear in a separate expandable group. They may also
  hold an explicit project role.
- Only system administrators initially see existing projects. They can find
  them with **Without project administrators** in **Access matrix** or
  **Bulk role changes**. A legacy project may have members before its first
  administrator. After that appointment, every change must leave at least one
  explicit administrator. Global status alone does not count.
- Check old and new roles before applying changes. Correct individual roles or
  exclude rows. Reductions and removals require opting in. The whole selection
  commits together. If the preview is stale, refresh and review it again.
  You can appoint a successor and demote yourself in the same batch.
- **Leave project** removes your explicit membership after confirmation.
  Content remains. An administrator can restore membership. System-wide
  privileges continue while your login remains in the environment list.

The audit records time, actor, target login and project where applicable, and
old and new values for registration, grants, roles, creator assignment,
departure, archive and restore. Project administrators see their project.
System administrators see the workspace log. Reading and repeated sign-ins
do not create audit records.

## Archive or revoke

Revoking a role removes that user's controls. Project jobs continue under the
remaining authorized users. Server-sent events refresh access and project
lists. Removing access clears unavailable data and returns the user to the list.

To stop project work, open the project overview and select **Archive project**.
Review the pending and active counts before confirming. The preview counts
persisted jobs and in-memory process graph jobs on the current server only.
It cannot count another server's in-memory jobs. Counts can change before
confirmation. Archiving cancels queued and running work and keeps completed
results. Members can read content and history from **Archive**. Administrators
can still manage membership and restore the project. Restoring does not restart
cancelled jobs. No role can delete a project.

## Integration limits

[Trusted MCP](mcp-integration.md) in gateway mode requires a separate private
`PROJECT_CREATOR_MCP_TOKEN` of at least 32 characters. Leave it empty to disable
the integration. Its tools run with system administrator access across the
installation owner's workspace, independent of the signed-in user's roles.
Only a trusted operator should configure the adapter.
Personal MCP credentials are tracked in [#493](https://github.com/VolkovDani/project-creator/issues/493).
Environment diagnostics in the system administration UI are tracked in
[#491](https://github.com/VolkovDani/project-creator/issues/491). Check service
logs for fatal startup errors.
