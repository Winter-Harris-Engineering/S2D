# HTTP API

Responses include `X-Request-ID` for correlation with [console logs](logging.md).

All endpoints use JSON under `/api/v1`. Errors use `application/problem+json` with `status` and `detail` fields. Browser requests authenticate with an HttpOnly `SameSite=Lax` cookie; CLI requests use an opaque bearer token. Unsafe browser requests must match either the configured public origin or the request's effective host.

The built `s2d` CLI can call any authorized endpoint through its configured server and device-login credential. The path is relative to `/api/v1` and omits the leading slash, such as `projects`. Redirects are not followed, so a response cannot move the credential to another URL. Each successful call prints one JSON value. HTTP 204 prints `null`; failures exit nonzero with `{"status": <HTTP status>, "error": "..."}` on stderr. Do not expose CLI configuration or grant an automation account more access than it needs.

For a first connection, use `s2d server s2d.example.com` and `s2d login`. Reuse existing configuration for normal API work: selecting a server again clears login and active project. Saved project scope does not change native API paths; include the exact project ID in a project route. See [CLI usage](cli-usage.md) for friendly commands and JSON result shapes.

```bash
s2d api get me
s2d api get 'projects?limit=50'
s2d api post projects --data '{"organizationId":"<organization-id>","name":"Build Planner","description":""}'
```

Read collection `page.nextCursor` and request the next page when present; do not assume a first page contains the complete organization or project. The friendly `s2d organizations list`, `projects list`, and `issues list` commands follow cursors automatically.

Collection endpoints for users, organizations, teams, projects, work items, and audit events accept `q`, `limit` (1–100, default 50), and an opaque `cursor`. Responses retain their resource array and include `page` with `limit`, `total`, and an optional `nextCursor`. Clients must treat cursors as opaque.

## Public

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/health` | Liveness and CLI discovery identity (`status`, `service`, `apiVersion`, release `version`) |
| `GET` | `/ready` | SQLite-backed readiness |
| `GET` | `/setup` | Determine whether first-run setup is required |
| `POST` | `/setup` | Atomically create the initial administrator; requires `setupToken`, the one-time token in the server log |
| `POST` | `/auth/login` | Create a browser session |
| `GET` | `/auth/sso` | Whether Microsoft and GitHub sign-in are enabled; no registration credentials |
| `GET` | `/auth/entra/start` | Begin Microsoft authorization; optional local `returnTo` |
| `GET` | `/auth/entra/callback` | Consume the browser-bound authorization response and establish an S2D session |
| `GET` | `/auth/github/start` | Begin GitHub OAuth authorization; optional local `returnTo` |
| `GET` | `/auth/github/callback` | Consume the browser-bound GitHub authorization response and establish an S2D session |
| `POST` | `/auth/logout` | Revoke the browser session |
| `POST` | `/auth/device/start` | Start CLI device authorization |
| `POST` | `/auth/device/token` | Poll once for an approved CLI token |

`POST /setup` takes `displayName`, `email`, `password`, and `setupToken`. A missing or wrong token returns `403`; once an administrator exists, setup returns `409`.

Setup, browser login, device-start, Microsoft and GitHub start/callback, and account-link requests are limited per client. The client is the connecting peer, or the address in `X-Forwarded-For` when the peer is listed in `S2D_TRUSTED_PROXIES`. IPv6 clients are grouped by `/64`. A throttled request returns `429` and `Retry-After: 60`.

## Authenticated

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/me` | Current user |
| `GET` | `/account/sso` | Current user's Microsoft `linked`/`enabled`, GitHub `githubLinked`/`githubEnabled`, and `passwordLogin` flags |
| `POST` | `/account/sso/link` | Confirm `{ "password": "..." }` in a browser session and return the Microsoft authorization URL |
| `POST` | `/account/github/link` | Confirm `{ "password": "..." }` in a browser session and return the GitHub authorization URL |
| `PATCH` | `/account/profile` | Update the current user's display name and email |
| `POST` | `/account/password` | Change the password and revoke every session except the current one |
| `GET` | `/account/sessions` | List active browser and CLI sessions |
| `DELETE` | `/account/sessions` | Revoke every session except the current one |
| `DELETE` | `/account/sessions/{sessionId}` | Revoke one owned, non-current session |
| `POST` | `/auth/device/approve` | Approve a CLI device code |
| `GET` | `/organizations` | List organizations available directly, through a team, or through administrator access |
| `GET` | `/organizations/{id}` | Read an available organization |
| `GET` | `/organizations/{id}/members` | List enabled effective members available for project sharing |
| `GET` | `/organizations/{id}/memberships` | List effective members with direct and team-derived sources |
| `GET` | `/organizations/{id}/teams` | List teams in an available organization |
| `GET` | `/organizations/{id}/projects` | List accessible organization projects, or all of them for an administrator |
| `GET` | `/teams` | List the current user's teams, or every team for an administrator |
| `GET`, `POST` | `/projects` | List accessible projects or create one in a required organization |
| `GET`, `PATCH`, `DELETE` | `/projects/{id}` | Read, update, or permanently delete a project; mutation requires owner/admin access |
| `PUT` | `/projects/{id}/owner/{userId}` | Transfer ownership to an enabled effective organization member |
| `GET`, `POST` | `/projects/{id}/labels` | List or create project labels |
| `DELETE` | `/projects/{id}/labels/{labelId}` | Delete a label and remove it from work items |
| `GET`, `POST` | `/projects/{id}/milestones` | List or create project milestones |
| `PATCH`, `DELETE` | `/projects/{id}/milestones/{milestoneId}` | Update/close or delete a milestone |
| `GET`, `POST` | `/projects/{id}/work-items` | List, search, or filter project work items; create an item |
| `GET`, `DELETE` | `/projects/{id}/work-items/by-number/{number}` | Read an issue by project-local number, or permanently delete it (editor/owner/admin) |
| `PATCH` | `/projects/{id}/work-items/{workItemId}` | Update the fields a request sends; `ifVersion` makes the update conditional |
| `GET` | `/projects/{id}/work-items/{workItemId}/activity` | List durable creation and change activity |
| `GET`, `POST` | `/projects/{id}/work-items/{workItemId}/comments` | List or add discussion comments |
| `DELETE` | `/projects/{id}/work-items/{workItemId}/comments/{commentId}` | Delete an authored comment, or any comment as an administrator |
| `GET` | `/projects/{id}/members` | List effective project access |
| `GET` | `/projects/{id}/direct-members` | List direct user grants separately from inherited team access |
| `PUT`, `DELETE` | `/projects/{id}/members/{userId}` | Owner/admin direct-user access management |
| `GET` | `/projects/{id}/teams` | List project team grants |
| `PUT`, `DELETE` | `/projects/{id}/teams/{teamId}` | Owner/admin team access management |

Work items have a project-local number, title, description, acceptance notes, status (`backlog`, `ready`, `in_progress`, or `done`), priority (`low`, `medium`, `high`, or `urgent`), optional assignee, due date, milestone, labels, creator, timestamps, version, comments, and immutable activity. Referenced labels and milestones must belong to the same project. Assignees must be enabled effective project members; another assignee returns `400`.

Work-item objects in list, by-number, create, and update responses include `milestoneId` and `assigneeId` when set, and beside them `milestone` (`id`, `title`, `closed`) and `assignee` (`id`, `displayName`, `email`), the same user fields project readers see on comments and activity.

From server 0.3.0, work-item objects, including the item in a `409` conflict, include `url`, the issue's page in the web app: `<S2D_PUBLIC_URL>/projects/<project ID>/issues/<number>`, for example `https://s2d.example.com/projects/6f1c…/issues/12`. Comment objects include `url` too: the issue's link followed by `#comment-<comment ID>`, which opens the issue, scrolls to the comment, and focuses it. Links start with `S2D_PUBLIC_URL`, not the request's host name, so they are right behind a reverse proxy. Opening a link while signed out shows the sign-in page and then the issue, at the comment for a comment link.

Work-item listing accepts `q`, `limit`, `cursor`, `status`, `priority`, `assignee` (user ID, or `unassigned`), `milestone` (milestone ID or `none`), `label` (label ID or `none` for items without labels), and `due` (`overdue` or `upcoming`). Any other query parameter returns `400` and names it, so a misspelled filter cannot return every item. Labels and milestones match by ID, not name. A due filter requires `today=YYYY-MM-DD`; the browser supplies its local calendar day and stored due dates are compared by their UTC date component. Completed work items are excluded from due-date triage. Filters and `q` apply to the full project before cursor pagination. Milestone list responses include whole-project `openCount` and `doneCount`; create/update responses do not recalculate these aggregates. Read the list after a mutation when current progress is needed. A by-number lookup enforces the same project read permission as listing.

### Plain text and size limits

Issue titles, descriptions, acceptance notes, and comments are plain text. The web app shows them as written, with their line breaks, and does not render Markdown, so `#`, `**`, and backticks appear as typed. Lay out technical text with a blank line between sections, `- ` at the start of each list item, and commands and paths on lines of their own.

Text limits count bytes of UTF-8, not characters. An accented letter takes 2 bytes, many symbols 3, and an emoji 4, so text that uses them reaches a limit in fewer characters. Text over a limit returns `400` with a message that names the field and its limit in bytes, such as `description must not exceed 10000 bytes`. Servers before 0.3.1 count the same bytes, but their messages say characters.

| Text | Limit in bytes |
| --- | --- |
| Issue `title` | At most 200; not blank |
| Issue `description` and `acceptanceNotes` | At most 10,000 each |
| Comment `body` | At most 5,000; not blank |
| Project and milestone `description` | At most 2,000 |
| Organization, team, project, and label `name`, and milestone `title` | 2 to 100 |
| User `displayName` | 2 to 100 |
| Search `q` | At most 200 |
| CLI device login `clientName` | At most 100 |

### Partial and conditional updates

A work-item `PATCH` changes only the fields the request sends; omitted fields keep their values. Validation applies to the fields sent: `title`, `status`, and `priority` may not be empty when present, an empty string clears `description`, `acceptanceNotes`, `assigneeId`, `milestoneId`, or `dueAt`, `labelIds: []` removes every label, and an explicit `null` clears the field like an empty value. Clients that send every field keep working. A request that changes nothing returns the item unchanged and writes no activity.

Each work item has a `version`, 1 when created, that rises by one with every change to its fields or labels, including when a deleted label or milestone, or an assignee losing project access, changes it. Send `ifVersion` with the version you read to make an update conditional:

```json
{ "description": "Revised scope", "ifVersion": 4 }
```

If the item is no longer at that version, nothing is written and the response is `409` with the current item as an extension member, so a client can compare and retry without another read:

```json
{ "status": 409, "detail": "issue #12 is at version 5, not 4; someone changed it after you read it, so read it again before updating", "item": { "id": "…", "version": 5 } }
```

`ifVersion` must be a positive integer. Servers before 0.2.0 replace every field on `PATCH` and reject `ifVersion` as an unknown field with `400`.

Deleting an issue is irreversible: associated comments, activity, and label links cascade, while an attributed audit event remains. A project-scoped number is never reused, even when the highest-numbered issue is deleted. An outsider cannot see the issue; a viewer cannot delete it. The CLI requires an additional `--confirm` flag before sending the DELETE request.

## Administrator

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`, `POST` | `/admin/users` | List/search or create users |
| `GET` | `/admin/updates` | Current version, release repository, automatic-check setting, whether an access token is saved, and the last check's newest server release version, release page, or error; never returns the token |
| `POST` | `/admin/updates/check` | Check the release repository now and return the same status |
| `PUT` | `/admin/updates/settings` | Save `{ "repository": "https://host/owner/repo", "automaticChecks": true }`; a repository on another host removes the saved token |
| `PUT`, `DELETE` | `/admin/updates/token` | Save `{ "token": "..." }` for a private release repository, or remove it |
| `GET`, `PUT` | `/admin/sso` | Read masked SSO settings or save Azure cloud, tenant/client IDs, a write-only secret, and enablement |
| `GET`, `PUT` | `/admin/github-sso` | Read masked GitHub OAuth settings or save service, client ID, write-only secret, and enablement |
| `PATCH` | `/admin/users/{userId}` | Change role or enabled state |
| `DELETE` | `/admin/users/{userId}` | Permanently remove an account and its access while retaining authored work |
| `POST` | `/admin/users/{userId}/reset-password` | Set a replacement password and revoke all target sessions |
| `GET` | `/admin/audit` | Search the append-only administration/access audit history |
| `POST` | `/admin/organizations` | Create an organization |
| `PATCH`, `DELETE` | `/admin/organizations/{organizationId}` | Rename or delete an empty organization |
| `GET`, `PUT`, `DELETE` | `/admin/organizations/{organizationId}/members/{userId?}` | List or manage direct membership |
| `POST` | `/admin/teams` | Create an organization team |
| `DELETE` | `/admin/teams/{teamId}` | Delete a team, its memberships, and its project grants |
| `GET`, `PUT`, `DELETE` | `/admin/teams/{teamId}/members/{userId?}` | List or manage team membership |

The store refuses to disable or demote the last active administrator. Team membership provides effective organization membership. Project access uses viewer/editor/owner roles; the strongest access path wins. Ownership transfer retains the previous owner as an editor. Deleting a non-empty organization returns `409` until its teams and projects are removed.

Named-resource requests accept names, not slugs. The service derives lowercase, dash-separated slugs for organizations, teams, and projects and regenerates them when names change. Unknown JSON fields—including client-supplied `slug` values—are rejected.

Account session identifiers are opaque token hashes, never bearer tokens. Session routes are ownership-scoped. Administrators cannot use recovery to reset their own password; self-service password change requires the current password.

SSO settings accept `{ "cloud": "usgovernment", "enabled": true, "tenantId": "<GUID>", "clientId": "<GUID>", "clientSecret": "<secret value>" }`. An omitted or empty secret retains the existing encrypted secret only when the cloud and registration IDs are unchanged. Responses contain `configuration` (`cloud`, `enabled`, `tenantId`, `clientId`), `secretConfigured`, `secretAvailable`, and the exact `redirectUri`; no credential or revision is returned. Cloud is one of `public`, `usgovernment`, or `china`; unknown/empty values are rejected. Omitting cloud preserves the saved selection, defaulting to `public` on a fresh installation. Schema 9 migrates existing settings to `public` without changing their encrypted credentials or identity links. Enabling requires a decryptable secret and an HTTPS public origin, except for loopback development. Configuration changes invalidate pending sign-ins and write an attributed audit event.

Microsoft authorization uses code flow, PKCE S256, a nonce, and a ten-minute single-use state cookie. Callbacks redirect with safe application error codes; raw provider diagnostics are never reflected. Only name/email and stable issuer/subject are retained. New identities become ordinary users with no organization/project grants. Email matches cannot link accounts; explicit linking requires the same authenticated browser session and current password. Existing password sign-in remains available. Disabling SSO prevents new Microsoft sign-ins; disabling the S2D user also revokes existing S2D sessions.

GitHub settings accept `{ "enabled": true, "mode": "public", "clientId": "<OAuth app client ID>", "clientSecret": "<secret>" }`. `public` uses GitHub.com by default. For GitHub Enterprise Server, use `"mode": "enterprise"` and `"enterpriseUrl": "https://github.example.com"` with that server's OAuth app credentials. The Enterprise URL must be an HTTPS origin. Register the exact `redirectUri` returned by the admin endpoint as the OAuth app's callback URL. Leaving `clientSecret` empty retains the encrypted secret only for the same service and client ID. Enabling requires a decryptable secret and an HTTPS public URL, except for loopback development. Responses omit the secret and revision. Changing configuration invalidates pending GitHub sign-ins.

GitHub authorization uses code flow, PKCE S256, and a browser-bound, single-use ten-minute state. The app requests `read:user` and `user:email`, then reads `/user` and `/user/emails` (`/api/v3` on Enterprise Server). It requires a verified primary email and keys identities by instance origin and numeric GitHub account ID. It does not store GitHub tokens or link by email. New identities are ordinary users without grants; existing accounts can link only through password confirmation in the initiating browser session. GitHub and Microsoft identities can attach to the same S2D account. CLI device login uses the same browser sign-in and S2D permissions.

Account deletion returns 204, or 409 when deleting the current account, the last active administrator, or an account that owns projects (transfer ownership first). It removes credentials, browser/CLI sessions, device approvals, SSO links/pending links, memberships and assignments. The deletion and its attributed audit event commit together. Missing users return 404; only administrators can delete users.

Authored issues, comments and activity remain. A deleted creator has an empty `creatorId`; historical author/actor objects retain their existing API shape with empty ID/email, `displayName: "Deleted user"`, ordinary role and disabled state. Deleted audit actors use the same placeholder; originally unattributed system events still omit the actor. A subsequent SSO sign-in may create a new ordinary account with the same email, but it inherits neither permissions nor authorship.
