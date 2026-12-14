# S2D CLI project-management reference

This reference targets the S2D CLI v0.4.0 or later. Check `s2d version --json` and the installed CLI's `--help` before relying on a flag. `s2d update --check --json` reports whether a newer CLI release exists. In an S2D source checkout, `make cli` builds Linux/Windows AMD64/ARM64 clients; the Linux AMD64 executable is `bin/cli/s2d-linux-amd64`.

Replace `PROJECT_ID`, `ISSUE_NUMBER`, and other uppercase placeholders with verified values before running commands. Write examples require the corresponding task authorization; example evidence must be replaced with actual results.

## Command index

Every command except `help` accepts `--json`. Project-scoped commands take `--project <name-or-slug-or-id>` or use the active project from `projects use`.

| Command | Options |
| --- | --- |
| `s2d version` | Aliases `s2d --version` and `s2d -V` |
| `s2d help [command]` | Same as `--help` or `-h` on any command; works offline |
| `s2d server <host-or-origin>` | Clears the saved login and active project |
| `s2d login` | `--no-browser` |
| `s2d whoami` | None |
| `s2d update` | `--check`, `--version X.Y.Z` (permits a downgrade), `--release-api <url>` (release mirror for tests) |
| `s2d organizations list` | None |
| `s2d projects list` | None |
| `s2d projects create` | `--organization <slug-or-id>` and `--name` (required), `--description` or `--description-file` |
| `s2d projects use <name-or-slug-or-id>` | None; the only command that saves a default project |
| `s2d projects current` | None |
| `s2d projects clear` | None |
| `s2d issues list` | `--project`, `--query`, `--status`, `--priority`, `--label <name-or-id-or-none>`, `--milestone <title-or-id-or-none>`, `--assignee <email-or-id-or-me-or-unassigned>`, `--due overdue\|upcoming`, `--fields <comma-separated-fields>` (with `--json`), `--limit <count>` |
| `s2d issues show` | `--project`, `--number` (required) |
| `s2d issues create` | `--project`, `--title` (required), `--description` or `--description-file`, `--acceptance-notes` or `--acceptance-notes-file`, `--status`, `--priority`, `--assignee`, `--due`, `--milestone`, `--labels` |
| `s2d issues update` | `--project`, `--number` (required), at least one of `--title`, `--description`, `--description-file`, `--acceptance-notes`, `--acceptance-notes-file`, `--status`, `--priority`, `--assignee`, `--due`, `--milestone`, `--labels`, and optionally `--if-version` |
| `s2d issues comment` | `--project`, `--number` (required), exactly one of `--body` or `--body-file` |
| `s2d issues delete` | `--project`, `--number` and `--confirm` (required) |
| `s2d labels list` | `--project` |
| `s2d labels create` | `--project`, `--name` and `--color` (required) |
| `s2d labels delete` | `--project`, `--label <name-or-id>` (required) |
| `s2d milestones list` | `--project` |
| `s2d milestones create` | `--project`, `--title` (required), `--description` or `--description-file`, `--due` |
| `s2d milestones update` | `--project`, `--milestone <title-or-id>` (required), and at least one of `--title`, `--description`, `--description-file`, `--due`, `--closed` |
| `s2d milestones delete` | `--project`, `--milestone <title-or-id>` (required) |
| `s2d api get <path>` | None; always emits JSON |
| `s2d api post <path>` | `--data <json>` or `--data-file <path>` |
| `s2d api patch <path>` | `--data <json>` or `--data-file <path>` |
| `s2d api put <path>` | `--data <json>` or `--data-file <path>` |
| `s2d api delete <path>` | None; the method is the confirmation |

## Connection and identity

Start with reads that preserve the existing configuration:

```bash
s2d version --json
s2d projects current --json
s2d whoami --json
s2d organizations list --json
s2d projects list --json
s2d issues create --help
s2d help milestones update
```

Only when configuring/changing a server, use `s2d server s2d.example.com`, then `s2d login` (or `s2d login --no-browser --json` in a headless session). `server` accepts a bare host/IP, optional port, or HTTP(S) origin and verifies S2D's health identity. Bare public hosts try HTTPS first; `localhost` and loopback/private IPs try HTTP on port 8080 first. An explicit origin selects that endpoint. Selecting even the same server clears login and active project. `login --no-browser` prints a browser approval link and code instead of opening a browser; login alone preserves any selected project and later commands recheck access.

## Optional project scope

Only `projects use` saves a default. Setup, login, list, and create never choose one automatically. These are alternatives to explicit selectors, not required setup steps:

```bash
s2d projects use "Delivery Planner" --json  # Only when a saved default is wanted
s2d projects current --json
s2d issues list --json                      # Uses that selection
s2d issues list --project PROJECT_ID --json # Overrides it for one command
s2d projects clear --json                   # Removes only the saved selection
```

Every issue/label/milestone action uses explicit `--project` first, otherwise the saved server-bound immutable ID. With neither, it fails with guidance for both options. Empty explicit values fail without fallback; overrides never rewrite the default. Names match case-insensitively, slugs exactly, and IDs take precedence. Quote names containing spaces; ambiguous names/slugs require an ID. Selection survives renames, but deleted/inaccessible projects and mismatched servers fail without choosing another project.

`current` fetches fresh server/project/organization identity and checks access when selected. When unset it succeeds offline with null project/organization; server is empty if unconfigured. `clear` works offline, is idempotent, and preserves server/login. Neither creates a config file when no selection exists. Prefer explicit IDs in automation; `S2D_CONFIG` can isolate complete configuration per job. Project listing remains global, creation still requires `--organization <slug-or-id>`, and native API paths remain explicit.

## Inspect and change work

```bash
s2d milestones list --project PROJECT_ID --json
s2d labels list --project PROJECT_ID --json
s2d issues list --project PROJECT_ID --status ready --json --fields number,title,status,priority,labels
s2d issues list --project PROJECT_ID --query login --status ready --json
s2d issues list --project PROJECT_ID --label LABEL_NAME --milestone "First release" --assignee me --priority high --json
s2d issues list --project PROJECT_ID --due overdue --json
s2d issues show --project PROJECT_ID --number ISSUE_NUMBER --json
s2d projects create --organization ORGANIZATION_ID --name "Delivery Planner" --description "Release planning" --json
s2d labels create --project PROJECT_ID --name reliability --color '#7950f2' --json
s2d milestones create --project PROJECT_ID --title "First release" --due YYYY-MM-DD --json
s2d issues create --project PROJECT_ID --title "Restore sign-in" --description "Reproduce and fix the reported failure." --acceptance-notes "Browser and CLI sign-in pass with the affected account type." --priority high --milestone "First release" --labels reliability --json
s2d issues create --project PROJECT_ID --title "Restore sign-in" --description-file description.md --acceptance-notes-file acceptance.md --priority high --json
s2d issues update --project PROJECT_ID --number ISSUE_NUMBER --status in_progress --assignee me --json
s2d issues update --project PROJECT_ID --number ISSUE_NUMBER --description-file description.md --if-version VERSION --json
s2d milestones update --project PROJECT_ID --milestone MILESTONE_ID --due none --json
s2d milestones update --project PROJECT_ID --milestone MILESTONE_ID --closed --json
```

Use the project and issue identities returned by creation; do not assume a new issue is number 1. After implementing and verifying the work, write the measured results to a UTF-8 file, then record completion and read it back:

```bash
s2d issues comment --project PROJECT_ID --number ISSUE_NUMBER --body-file evidence.md --json
s2d issues update --project PROJECT_ID --number ISSUE_NUMBER --status done --json
s2d issues show --project PROJECT_ID --number ISSUE_NUMBER --json
```

- `issues create` requires a title and resolved scope (explicit or active); defaults are `backlog` and `medium`. `issues update` requires a positive project-local number and at least one field, and sends only the fields given, so changes others made to other fields are kept.
- Every issue has a `version` that rises with each change. When rewriting text based on an earlier `issues show --json`, pass that `item.version` with `--if-version`. If the issue changed since, nothing is written and the command fails with status 409, naming the current version: read the issue again, merge, and retry. `--if-version` and `--label` need S2D server 0.2.0 or later; with an older server they fail with a `requires S2D server 0.2.0 or later` message.
- Status values: `backlog`, `ready`, `in_progress`, `done`. Priorities: `low`, `medium`, `high`, `urgent`. `issues list` filters by `--query`, `--status`, `--priority`, `--label`, `--milestone`, `--assignee`, and `--due`; they combine and apply to the whole project. `--label` and `--milestone` take a name, title, or ID, or `none`; `--assignee` takes an email, ID, `me`, or `unassigned`; `--due` is `overdue` or `upcoming` by the local date. An unknown label, milestone, or assignee fails instead of listing nothing.
- `issues list --json` returns every field of every issue, including full descriptions. To choose work, list with `--fields number,title,status,priority,labels` (the API's field names; an unknown name fails and lists the valid ones), then `issues show --json` only the issues you need. `--limit N` stops after N issues, highest number first, without reading further pages.
- Planning fields: `--description`, `--acceptance-notes`, `--due`, `--milestone <title-or-id>`, `--labels <comma-separated-names-or-ids>` (at most 20), and `--assignee <email-or-id-or-me>`. Labels/milestones must belong to this project; assignees must be enabled effective project members. Prefer IDs when names are ambiguous. Issue JSON names the milestone and assignee beside their IDs.
- Pass long, multiline, or technical text through a file instead of an inline flag, so the shell cannot change backticks, `$`, or quotes: `--description-file`, `--acceptance-notes-file`, `--body-file`, and `api --data-file`, with `-` for standard input (one flag per command). Files must be UTF-8; a byte-order mark is removed and CRLF becomes LF. Missing, empty, oversize, UTF-16, non-UTF-8, and NUL-containing files fail before any request. Clear a field with an empty inline value, such as `--description ""`, never an empty file.
- Issue and milestone due dates accept `YYYY-MM-DD` or RFC3339; date-only values use noon UTC. Use an agreed date, not a copied example deadline. Clear with `--due none`, `--assignee none`, `--milestone none`, or `--labels none`. Empty strings clear description/acceptance notes.
- Comments accept exactly one of `--body` or `--body-file`. The body must be nonblank and at most 5000 bytes. Use a file for multiline evidence so shell quoting does not alter it.
- Links: on S2D server 0.3.0 or later, issue JSON includes `url`, the issue's web page, and comment JSON includes `url`, which opens the issue at that comment. Report these links rather than building URLs. Human output of `issues create`, `update`, `comment`, and `show` prints the link, built from the configured server for older servers.
- Issue text and comments are plain text; see [Write plain text](#write-plain-text). The server's limits count bytes of UTF-8, not characters: issue titles 200, issue descriptions and acceptance notes 10,000 each, comments 5,000, project and milestone descriptions 2,000, and project and label names and milestone titles 2 to 100. From server 0.3.1, a value over its limit fails with a message that names the field and its limit in bytes, such as `description must not exceed 10000 bytes`.
- `milestones update` matches `--milestone` by title (case-insensitive) or ID and accepts a new title, description, due date, and `--closed` or `--closed=false`. Read milestone lists for whole-project `openCount`/`doneCount`; mutation results do not recalculate progress.
- `labels create` needs a six-digit hex color; quote `#RRGGBB` so the shell does not treat it as a comment.

## Write plain text

S2D shows issue titles, descriptions, acceptance notes, and comments as written, with their line breaks. It does not render Markdown, so `#`, `**`, and backticks appear as typed. Lay out a technical ticket with a blank line between sections, `- ` at the start of each list item, and commands and paths on lines of their own:

```text
Sign-in fails for an email address with a plus sign.

Steps
- Create the user first+test@example.com.
- Sign in from the CLI:
  s2d login --no-browser

Expected
- The CLI signs in, and s2d whoami names the user.
```

Accented letters, symbols, and emoji take 2 to 4 bytes each, so text that uses them reaches a limit in fewer characters.

## Delete deliberately

Deletion needs an explicit user request and a read of the exact target first:

```bash
s2d labels delete --project PROJECT_ID --label LABEL_ID --json
s2d milestones delete --project PROJECT_ID --milestone MILESTONE_ID --json
s2d issues delete --project PROJECT_ID --number ISSUE_NUMBER --confirm --json
```

- Label and milestone deletion removes those references from existing issues.
- `issues delete` permanently removes the issue, discussion, and activity. An audit event remains and numbers are not reused. There is no in-app undo. Editors, owners, and administrators can delete; viewers cannot. `--json` never bypasses `--confirm`.

## Help and JSON results

Help at root/group/leaf levels is offline and lists flags, defaults, accepted values, constraints, examples, and result shapes. Errors name flags with two dashes, such as `unknown flag --tags` or `--number must be a whole number`. Options can follow positional arguments. Boolean false uses `--closed=false`, not `--closed false`. String values resembling `--help`/`--json` remain literal; `--` ends option parsing. Unknown flags, missing values, and extra positional arguments fail before a write.

Every operational action accepts `--json`; native `api` always emits JSON. Success writes one JSON value plus a newline to stdout. Failure exits 1, leaves stdout clean, and writes `{"error":"…","status":403}` to stderr; `status` is omitted without an HTTP failure status. Help stays readable text.

| Action | Result |
| --- | --- |
| `version` | `{"version":"…"}` |
| `whoami` | The complete user object |
| Friendly lists | Complete arrays, including `[]`; all pages are followed. `issues list --fields` keeps only the named fields, and `--limit` stops early |
| `issues show` | `{"item":{…},"activity":[…],"comments":[…]}`; `url` on the item and each comment from server 0.3.0 |
| Project create | `{"project":{…}}` |
| Issue create/update | `{"item":{…}}`, with `url` from server 0.3.0 |
| Issue comment | `{"comment":{…}}` with ID, author, timestamp, and `url` from server 0.3.0 |
| Label create | `{"label":{…}}` |
| Milestone create/update | `{"milestone":{…}}` |
| Issue/label/milestone delete | `{"deleted":true,"resource":"issue\|label\|milestone","projectId":"…","id":"…"}`; issues also include `number` |
| `server` | `{"server":"…","authenticated":false}` |
| `login` | `{"server":"…","authenticated":true}` |
| `projects use` / `current` / `clear` | `{"server":"…","organization":{…},"project":{…}}`; null objects when unset/cleared |
| `update` | `{"currentVersion":"…","targetVersion":"…","status":"checked\|unchanged\|updated\|pending"}` |

Mutations preserve the original API envelope, including fields unknown to the client, without a follow-up GET. Consumers should tolerate additional properties. JSON login progress is stderr JSON Lines (`authorization_required`, optionally `browser_open_failed`), followed by one stdout success or a stderr error. No authentication token or internal device-polling secret is printed. On Windows, `update` reports `pending` until the replacement completes after the CLI exits. See the [complete CLI contract](https://github.com/Winter-Harris-Engineering/S2D/blob/main/docs/cli-usage.md#json-contract).

## Advanced triage with the native API

```bash
s2d api get 'projects?limit=100'
s2d api get 'projects/PROJECT_ID/milestones'
s2d api get 'projects/PROJECT_ID/work-items?status=ready&priority=high&limit=100'
s2d api get 'projects/PROJECT_ID/work-items?milestone=none&assignee=unassigned'
s2d api get 'projects/PROJECT_ID/work-items?due=overdue&today=YYYY-MM-DD'
s2d api get 'projects/PROJECT_ID/work-items?limit=100&cursor=URL_ENCODED_CURSOR'
s2d api get 'projects/PROJECT_ID/members'
```

Prefer the `issues list` filters, which resolve names and follow every page. Replace `YYYY-MM-DD` with the relevant user's current calendar day and URL-encode query values. Work-item filters are `q` (at most 200 bytes), `status`, `priority`, `assignee` (user ID or `unassigned`), `milestone` (ID or `none`), `label` (ID or `none`; server 0.2.0 or later), and `due` (`overdue` or `upcoming`). Labels and milestones match by ID only. An unknown parameter returns 400 on server 0.2.0 or later. Due filters require `today` and exclude completed issues. Filters apply before pagination. Paged collections, such as organizations, projects, and work items, accept `limit` 1–100 (default 50); follow each opaque `page.nextCursor` while retaining the same filters. Label, milestone, member, comment, and activity lists return the complete set. Milestone listing returns whole-project progress counts.

`s2d api <get|post|patch|put|delete> <relative-path> [--data JSON]` uses the configured endpoint and device token. Paths omit `/api/v1` and the leading slash, such as `projects/PROJECT_ID/milestones`; Git Bash on Windows rewrites an argument that starts with `/` into a file path. Arbitrary hosts, redirects, and dot segments are rejected. Project routes must identify the project explicitly, regardless of saved scope. Success returns the API JSON or `null` for HTTP 204. Inspect the [API contract](https://github.com/Winter-Harris-Engineering/S2D/blob/main/docs/api.md) and current server behavior before low-level mutations:

```bash
s2d api post projects/PROJECT_ID/labels --data '{"name":"cli","color":"#0891b2"}'
s2d api patch projects/PROJECT_ID/work-items/ITEM_ID --data '{"title":"Revised title","ifVersion":VERSION}'
s2d api post projects/PROJECT_ID/work-items --data-file issue.json
s2d api put projects/PROJECT_ID/members/USER_ID --data '{"role":"viewer"}'
s2d api delete projects/PROJECT_ID/labels/LABEL_ID
```

On server 0.2.0 or later, a work-item `PATCH` changes only the fields it sends, and `ifVersion` makes it conditional: a stale version writes nothing and returns 409 with the current item.

Never copy the private configuration or bearer token into the repository.
