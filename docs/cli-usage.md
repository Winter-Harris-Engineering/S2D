# CLI usage

The S2D CLI provides offline help, JSON results, and optional project scope. The CLI is versioned and released separately from the server, as `cli-vX.Y.Z` [GitHub Releases](https://github.com/Winter-Harris-Engineering/S2D/releases).

Install using the [README](../README.md), or invoke a locally built binary from `bin/cli/`. See [CLI release operations](cli-distribution.md) for packaging and updates.

For a first connection, select your server and complete browser approval. Selecting a server again, even the same one, clears the saved login and active project. Reuse an existing connection for routine work.

```bash
s2d server localhost
s2d login
```

Inspect identity and projects before writing:

```bash
s2d version --json
s2d projects current --json
s2d whoami --json
s2d issues --help
s2d organizations list --json
s2d projects list --json
s2d issues list --project control-plane --json
s2d issues show --project control-plane --number 1 --json
```

Replace example names and issue numbers with actual targets. Project names can be quoted; IDs avoid ambiguity. For a new project and its first planning items:

```bash
s2d projects create --organization engineering --name "Control Plane" --json
s2d labels create --project control-plane --name feature --color '#7950f2' --json
s2d milestones create --project control-plane --title v1 --json
s2d issues create --project control-plane --title "Ship the first milestone" --acceptance-notes "All checks pass" --milestone v1 --labels feature --priority high --json
```

`s2d api <get|post|patch|put|delete> <path> [--data JSON]` uses the same configured server, scoped token, and `/api/v1` endpoints as the web app. It emits JSON on stdout (including `null` for a successful empty response) and JSON errors on stderr. Paths are relative to `/api/v1`, such as `projects/PROJECT_ID/members`; it will not send credentials to an arbitrary URL. A leading slash is optional, but Git Bash on Windows rewrites an argument that starts with `/` into a file path, so write paths without one. Use ordinary, permission-scoped accounts for agents and scripts.
`server` accepts a bare host/IP, an optional port, or an explicit HTTP(S) origin and verifies a compatible s2d API through its health identity. Bare loopback hosts and private IPs try the native development endpoint (`http://<host>:8080`) first; public hosts try standard HTTPS first. An explicit origin selects that endpoint. `login` then opens that same server in a browser, asks the signed-in user to approve a short code, and stores the resulting token in the operating system’s `s2d` configuration directory with mode `0600`. Use `s2d login --no-browser` for headless or remote environments. Project creation requires an organization available through direct membership, team membership, or administrator access.

Issue commands accept a project name, slug or ID, or an optional active project; `issues show` includes planning fields, discussion, and durable activity; `issues update` preserves fields that are not explicitly supplied; `issues comment` contributes to the shared discussion; and `--assignee none`, `--milestone none`, `--labels none`, or `--due none` clear optional fields. Issue due dates accept `YYYY-MM-DD` or RFC3339; date-only values use noon UTC. Empty strings clear descriptions and acceptance notes. `issues comment --body-file <path>` reads a UTF-8 file for multiline text instead of relying on shell quoting; it cannot be combined with `--body`.

Every operational command accepts `--json`, including writes, `server`, `login`, and `update`; `s2d api` already emits JSON and accepts the flag for consistency. Human output remains the default for other commands. `--help` and `s2d help <command>` work without configuration or network access at root, group, and leaf levels. Leaf help lists actual flags, defaults, requirements, allowed values, clearing behavior, examples, and its JSON result shape. Permanent issue removal is available to project editors, owners, and administrators through `issues delete --project <project> --number <number> --confirm`; it removes comments and activity, writes an audit event, and never reuses the issue number. Verify the exact target before using it.

`labels` and `milestones` use the same explicit or active project scope. Labels can be listed, created with a six-digit hex color, or deleted by name/ID. Milestones can be listed, created, updated, closed/reopened with `--closed` or `--closed=false`, and deleted by title/ID. `--due YYYY-MM-DD` or RFC3339 sets a milestone target (date-only values use noon UTC); `--due none` clears it. Milestone lists provide whole-project progress counts; create/update results do not recalculate those counts. Deleting a label or milestone removes that reference from existing issues, so use these commands deliberately. `s2d api` remains available for structured JSON workflows.


## JSON contract

Successful JSON commands write exactly one JSON value plus a newline to stdout, without a success banner. Failures exit 1, write an `{"error":"…","status":403}` object to stderr, and omit `status` when no failing HTTP status is available. Flag parsing does not print extra prose before that error. Help remains readable text.

| Action | JSON result |
| --- | --- |
| `version` | `{"version":"…"}` |
| `whoami` | Complete user object |
| Organization/project/issue/label/milestone lists | Array of complete objects; `[]` when empty; follows all pages |
| `issues show` | `{"item":{…},"activity":[…],"comments":[…]}` |
| Project create | Original API envelope `{"project":{…}}` |
| Issue create/update | Original API envelope `{"item":{…}}` |
| Issue comment | Original API envelope `{"comment":{…}}`, including comment ID, author and timestamp |
| Label create | Original API envelope `{"label":{…}}` |
| Milestone create/update | Original API envelope `{"milestone":{…}}`; use milestone listing for aggregated progress counts |
| Issue/label/milestone delete | `{"deleted":true,"resource":"issue\|label\|milestone","projectId":"…","id":"…"}`; issues also include `number` |
| `server` | `{"server":"…","authenticated":false}`; selecting a server clears its saved login and active project |
| `projects use` / `projects current` | `{"server":"…","organization":{…},"project":{…}}`; current uses null for both objects when unset |
| `projects clear` | `{"server":"…","organization":null,"project":null}` |
| `login` | `{"server":"…","authenticated":true}` after credentials are saved |
| `update` | `{"currentVersion":"…","targetVersion":"…","status":"checked\|unchanged\|updated\|pending"}` |
| `api` | Original API JSON, or `null` for HTTP 204; API collection cursors must be followed explicitly |

Mutation JSON preserves every field returned by the server, including additional fields a newer server may introduce. It does not perform an extra read after writing. Existing read shapes stay compatible; consumers should tolerate additional object properties. A deletion acknowledgement appears only after the server accepts removal. `--json` never bypasses required confirmation or permissions.

For JSON login, stderr is JSON Lines: an `authorization_required` event supplies the verification URI, user code and expiry; `browser_open_failed` reports an automatic browser-launch failure. A failure may follow these events as the final error object with exit 1. Stdout contains only the final successful result. Authentication tokens and the internal polling device secret are not printed by login/server commands. The low-level `api` command intentionally returns the requested endpoint's response.

For updates, `currentVersion` means the version at invocation start. `checked` performs no installation; `unchanged` means the target is already installed; `updated` means replacement completed; `pending` means the verified Windows replacement was scheduled to run after this process exits. A pending result does not claim the later replacement succeeded. Release downloads never use S2D credentials.

Use the returned issue number for subsequent commands; `1` below is an example. Write actual verification results to `evidence.txt` before recording completion.

```bash
s2d issues update --help
s2d help milestones update
s2d projects create --organization engineering --name "Delivery" --json
s2d issues create --project delivery --title "Improve login" --json
s2d issues comment --project delivery --number 1 --body-file evidence.txt --json
s2d issues update --project delivery --number 1 --status done --json
s2d issues show --project delivery --number 1 --json
s2d update --check --json
```

Options follow the command/subcommand and may appear before or after positional arguments, such as `s2d server localhost --json`. Boolean values use `--closed=false` or `--json=false`, not a separate `false` argument. String values that look like options remain literal: `--title --help` sets that title rather than displaying help. `--` ends option parsing. Unknown flags, missing values, and extra positional arguments fail before a write.

## Project scope

Project selection is optional. Nothing selects a default automatically: server setup, login, listing and creating projects leave it unset. Only `projects use` sets it.

```bash
s2d projects use "Control Plane"
s2d projects current
s2d issues list                       # Uses Control Plane
s2d issues list --project another-id  # One-command override
s2d projects current --json
s2d projects clear
s2d issues list --project control-plane
```

Every issue, label and milestone command follows the same precedence:

1. An explicit `--project <name-or-slug-or-id>` wins and does not change the saved selection. An explicitly empty value is an error, even with an active project.
2. Otherwise, use the optional active project, after checking that it still exists and is accessible on the selected server.
3. With neither, fail clearly: `--project is required when no active project is set; pass --project <name-or-slug-or-id> or run s2d projects use <name-or-slug-or-id>`.

Names match case-insensitively; slugs match exactly. Quote names containing spaces. IDs take precedence over names/slugs; ambiguous names/slugs require an ID. Selection follows every page of accessible projects and stores only its immutable ID and server in the existing private CLI configuration. Project renames retain the selection. The server still checks permissions on every action.

`projects current` shows the server, organization and project names/IDs using current server data. With no selection it succeeds offline, returns null project/organization in JSON, and does not create a config file; the server string is empty when unconfigured. With a selection it requires login and rechecks access. Deleted/inaccessible or wrong-server selections fail without choosing another project; an explicit `--project` can override a stale default.

`projects clear` works offline, preserves the server/login and is idempotent. `server` clears both login and active project, including when selecting the same server again. Reauthenticating through `login` preserves an explicitly selected project, but subsequent use still validates access for the new identity.

`projects list` continues to show all accessible projects; project creation still requires `--organization`, and `api` paths remain explicit. Automation can keep using `--project` or isolate complete CLI configuration with `S2D_CONFIG`. No repository-local default or project environment variable is introduced.
