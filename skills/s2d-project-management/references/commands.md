# S2D CLI project-management reference

Check `s2d version --json` and the installed CLI's `--help` before relying on a flag. In this repository, `make cli` builds Linux/Windows AMD64/ARM64 clients. The Linux AMD64 executable is `bin/cli/s2d-linux-amd64`.

Replace `PROJECT_ID`, `ISSUE_NUMBER`, and other uppercase placeholders with verified values before running commands. Write examples require the corresponding task authorization; example evidence must be replaced with actual results.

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

Only when configuring/changing a server, use `s2d server s2d.example.com`, then `s2d login`. `server` accepts a bare host/IP, optional port, or HTTP(S) origin and verifies S2D's health identity. Bare public hosts try HTTPS first; loopback/private IPs try HTTP on port 8080 first. An explicit origin selects that endpoint. Selecting even the same server clears login and active project. `login --no-browser` prints a browser approval link for a headless session; login alone preserves any selected project and later commands recheck access.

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
s2d issues list --project PROJECT_ID --query login --status ready --json
s2d issues show --project PROJECT_ID --number ISSUE_NUMBER --json
s2d projects create --organization ORGANIZATION_ID --name "Delivery Planner" --json
s2d labels create --project PROJECT_ID --name reliability --color '#7950f2' --json
s2d milestones create --project PROJECT_ID --title "First release" --json
s2d issues create --project PROJECT_ID --title "Restore sign-in" --description "Reproduce and fix the reported failure." --acceptance-notes "Browser and CLI sign-in pass with the affected account type." --priority high --milestone "First release" --labels reliability --json
s2d issues update --project PROJECT_ID --number ISSUE_NUMBER --status in_progress --json
```

Use the project and issue identities returned by creation; do not assume a new issue is number 1. After implementing and verifying the work, write the measured results to a UTF-8 file, then record completion and read it back:

```bash
s2d issues comment --project PROJECT_ID --number ISSUE_NUMBER --body-file evidence.md --json
s2d issues update --project PROJECT_ID --number ISSUE_NUMBER --status done --json
s2d issues show --project PROJECT_ID --number ISSUE_NUMBER --json
```

- `issues create` requires a title and resolved scope (explicit or active); defaults are `backlog` and `medium`. `issues update` requires a positive project-local number and at least one field; omitted fields are preserved.
- Status values: `backlog`, `ready`, `in_progress`, `done`. Priorities: `low`, `medium`, `high`, `urgent`. Friendly issue list filters are only `--query` and `--status`; use the API for other filters.
- Planning fields: `--description`, `--acceptance-notes`, `--due`, `--milestone <title-or-id>`, `--labels <comma-separated-names-or-ids>`, and `--assignee <email-or-id>`. Labels/milestones must belong to this project; assignees must be enabled effective project members. Prefer IDs when names are ambiguous.
- Issue and milestone due dates accept `YYYY-MM-DD` or RFC3339; date-only values use noon UTC. Use an agreed date, not a copied example deadline. Clear with `--due none`, `--assignee none`, `--milestone none`, or `--labels none`. Empty strings clear description/acceptance notes.
- Comments accept exactly one of `--body` or `--body-file`. File text must be nonblank UTF-8, at most 5000 bytes. Use a file for multiline evidence so shell quoting does not alter it.
- `milestones update --project PROJECT_ID --milestone MILESTONE_ID` accepts title, description, due date, and `--closed` or `--closed=false`. Read milestone lists for whole-project `openCount`/`doneCount`; mutation results do not recalculate progress.
- `labels delete --project PROJECT_ID --label LABEL_ID --json` and `milestones delete --project PROJECT_ID --milestone MILESTONE_ID --json` remove references from existing issues. Verify the intended target first.
- `issues delete --project PROJECT_ID --number ISSUE_NUMBER --confirm --json` permanently removes the issue, discussion, and activity. It requires an explicit user request and exact-target read; an audit event remains and numbers are not reused. Editors, owners, and administrators can delete; viewers cannot.

## Help and JSON results

Help at root/group/leaf levels is offline and lists flags, defaults, accepted values, constraints, examples, and result shapes. Options can follow positional arguments. Boolean false uses `--closed=false`, not `--closed false`. String values resembling `--help`/`--json` remain literal; `--` ends option parsing.

Every operational action accepts `--json`; native `api` always emits JSON. Success writes one JSON value plus a newline to stdout. Failure exits 1, leaves stdout clean, and writes `{"error":"…","status":403}` to stderr; `status` is omitted without an HTTP failure status. Help stays readable text.

| Action | Result |
| --- | --- |
| Friendly lists | Complete arrays, including `[]`; all pages are followed |
| `issues show` | `{"item":{…},"activity":[…],"comments":[…]}` |
| Project create | `{"project":{…}}` |
| Issue create/update | `{"item":{…}}` |
| Issue comment | `{"comment":{…}}` with ID, author, timestamp |
| Label create | `{"label":{…}}` |
| Milestone create/update | `{"milestone":{…}}` |
| Issue/label/milestone delete | `{"deleted":true,"resource":"issue|label|milestone","projectId":"…","id":"…"}`; issues also include `number` |
| `projects use` / `current` / `clear` | `{"server":"…","organization":{…},"project":{…}}`; null objects when unset/cleared |

Mutations preserve the original API envelope, including fields unknown to the client, without a follow-up GET. Consumers should tolerate additional properties. JSON login progress is stderr JSON Lines (`authorization_required`, optionally `browser_open_failed`), followed by one stdout success or a stderr error. No authentication token or internal device-polling secret is printed. See the [complete CLI contract](../../../../docs/cli-usage.md#json-contract) for setup/update shapes and deferred Windows replacement semantics.

## Advanced triage with the native API

```bash
s2d api get 'projects?limit=100'
s2d api get 'projects/PROJECT_ID/milestones'
s2d api get 'projects/PROJECT_ID/work-items?status=ready&priority=high&limit=100'
s2d api get 'projects/PROJECT_ID/work-items?milestone=none&assignee=unassigned'
s2d api get 'projects/PROJECT_ID/work-items?due=overdue&today=YYYY-MM-DD'
s2d api get 'projects/PROJECT_ID/work-items?limit=100&cursor=URL_ENCODED_CURSOR'
```

Replace `YYYY-MM-DD` with the relevant user's current calendar day and URL-encode query values. Filters are `q`, `status`, `priority`, `assignee` (user ID or `unassigned`), `milestone` (ID or `none`), and `due` (`overdue` or `upcoming`). Due filters require `today` and exclude completed issues. Filters apply before pagination. Paged collections accept `limit` 1–100 (default 50); follow each opaque `page.nextCursor` while retaining the same filters. Milestone listing returns whole-project progress counts.

`s2d api <get|post|patch|put|delete> <relative-path> [--data JSON]` uses the configured endpoint and device token. Paths omit `/api/v1` and the leading slash, such as `projects/PROJECT_ID/milestones`; Git Bash on Windows rewrites an argument that starts with `/` into a file path. Project routes must identify the project explicitly, regardless of saved scope. Success returns the API JSON or `null` for HTTP 204. Inspect the [API contract](../../../../docs/api.md) and current server behavior before low-level mutations. Never copy the private configuration or bearer token into the repository.
