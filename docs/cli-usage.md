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

Find work with filters. They combine with each other and with `--status` and `--query`, and apply to the whole project before paging:

```bash
s2d issues list --project control-plane --label feature --milestone v1 --json
s2d issues list --project control-plane --assignee me --priority high --due overdue
s2d issues list --project control-plane --label none --milestone none --assignee unassigned
```

`--label` takes a label name or ID, `--milestone` a milestone title or ID, and both accept `none`. `--assignee` takes a project member's email or ID, `me`, or `unassigned`. `--priority` is `low`, `medium`, `high`, or `urgent`, and `--due` is `overdue` or `upcoming`, judged by your local calendar day; done issues are left out. An unknown label, milestone, or assignee fails instead of listing nothing. `--label` requires S2D server 0.2.0 or later: an older server ignores it, so the CLI fails with `--label requires S2D server 0.2.0 or later` instead.

`issues list --json` returns every field of every issue, including full descriptions and acceptance notes. To keep only some fields, pass `--fields` with the API's field names; an unknown name fails before any request and lists the valid ones. A field the server doesn't send, such as `version` from a server before 0.2.0, is left out. `--limit N` stops after N matching issues, highest number first, without reading further pages; it works with human output too.

```bash
s2d issues list --project control-plane --status ready --json --fields number,title,status,priority,labels
s2d issues list --project control-plane --label bug --limit 10
```

`s2d api <get|post|patch|put|delete> <path> [--data JSON | --data-file <path>]` uses the same configured server, scoped token, and `/api/v1` endpoints as the web app. It emits JSON on stdout (including `null` for a successful empty response) and JSON errors on stderr. Paths are relative to `/api/v1`, such as `projects/PROJECT_ID/members`; it will not send credentials to an arbitrary URL. A leading slash is optional, but Git Bash on Windows rewrites an argument that starts with `/` into a file path, so write paths without one. Use ordinary, permission-scoped accounts for agents and scripts.
`server` accepts a bare host/IP, an optional port, or an explicit HTTP(S) origin and verifies a compatible s2d API through its health identity. Bare loopback hosts and private IPs try the native development endpoint (`http://<host>:8080`) first; public hosts try standard HTTPS first. An explicit origin selects that endpoint. `login` then opens that same server in a browser, asks the signed-in user to approve a short code, and stores the resulting token in the operating system’s `s2d` configuration directory with mode `0600`. Use `s2d login --no-browser` for headless or remote environments. Project creation requires an organization available through direct membership, team membership, or administrator access.

Issue commands accept a project name, slug or ID, or an optional active project, and find an issue by its number with one request. `issues show` prints the issue's fields (including assignee, creator, and created and updated times in local time; a due date set as a date shows as `YYYY-MM-DD`), its description and acceptance notes indented under their own headings, and activity and comments as one timeline, oldest first; `issues show --json` gives the exact text. `issues comment` contributes to the shared discussion, and `--assignee none`, `--milestone none`, `--labels none`, or `--due none` clear optional fields. `--assignee me` selects you on `issues create`, `issues update`, and `issues list`. Issue due dates accept `YYYY-MM-DD` or RFC3339; date-only values use noon UTC. Empty strings clear descriptions and acceptance notes.

`issues create`, `issues update`, and `issues show` print the issue's web link, and `issues comment` prints the comment's link, which opens the issue at that comment. In JSON output the links are the `url` fields that servers from 0.3.0 send. With an older server, human output builds the same links from the server address the CLI uses:

```text
$ s2d issues comment --project control-plane --number 12 --body-file evidence.md
Commented on #12 Ship the first milestone
https://s2d.example.com/projects/6f1c…/issues/12#comment-0b9e…
```

`issues update` sends only the fields you give, so a change someone else made to another field after you last read the issue stays. Every issue has a `version`, shown by `issues show --json`, that rises with each change. When you rewrite text based on an earlier read, pass that read's version with `--if-version`: if anyone changed the issue since, nothing is written and the command fails, naming the current version (with `--json`, the error has status 409). Read the issue again, then retry. With a server before 0.2.0, which replaces every field, `issues update` sends the whole issue as it read it, and `--if-version` fails with `--if-version requires S2D server 0.2.0 or later`.

```bash
s2d issues show --project control-plane --number 12 --json    # note item.version, such as 4
s2d issues update --project control-plane --number 12 --description-file revised.md --if-version 4 --json
```

Every operational command accepts `--json`, including writes, `server`, `login`, and `update`; `s2d api` already emits JSON and accepts the flag for consistency. Human output remains the default for other commands. `--help` and `s2d help <command>` work without configuration or network access at root, group, and leaf levels. Leaf help lists actual flags, defaults, requirements, allowed values, clearing behavior, examples, and its JSON result shape. Errors name flags with two dashes, as help does: `unknown flag --tags`, `--title needs a value`, `--number must be a whole number`, or `--closed must be true or false`. Permanent issue removal is available to project editors, owners, and administrators through `issues delete --project <project> --number <number> --confirm`; it removes comments and activity, writes an audit event, and never reuses the issue number. Verify the exact target before using it.

`labels` and `milestones` use the same explicit or active project scope. Labels can be listed, created with a six-digit hex color, or deleted by name/ID. Milestones can be listed, created, updated, closed/reopened with `--closed` or `--closed=false`, and deleted by title/ID. `--due YYYY-MM-DD` or RFC3339 sets a milestone target (date-only values use noon UTC); `--due none` clears it. Milestone lists provide whole-project progress counts; create/update results do not recalculate those counts. Deleting a label or milestone removes that reference from existing issues, so use these commands deliberately. `s2d api` remains available for structured JSON workflows.

## Issue text is plain text

Issue titles, descriptions, acceptance notes, and comments are plain text. The web app shows them as written, with their line breaks, and does not render Markdown, so `#`, `**`, and backticks appear as typed. Put a blank line between sections, start each list item with `- `, and put commands and paths on lines of their own:

```text
Sign-in fails for an email address with a plus sign.

Steps
- Create the user first+test@example.com.
- Sign in from the CLI:
  s2d login --no-browser

Expected
- The CLI signs in and s2d whoami names the user.
```

Limits count bytes of UTF-8, not characters. An accented letter takes 2 bytes, many symbols 3, and an emoji 4, so text that uses them reaches a limit in fewer characters.

| Text | Flags | Limit |
| --- | --- | --- |
| Issue title | `--title` on `issues create` and `issues update` | 200 bytes; not blank |
| Issue description and acceptance notes | `--description`, `--acceptance-notes`, and their file flags | 10,000 bytes each |
| Comment | `--body` and `--body-file` | 5,000 bytes; not blank |
| Project and milestone description | `--description` and `--description-file` on `projects create`, `milestones create`, and `milestones update` | 2,000 bytes |
| Project and label name, milestone title | `--name` on `projects create` and `labels create`, `--title` on `milestones create` and `milestones update` | 2 to 100 bytes |

The server checks inline text. Its error names the field and the limit in bytes, such as `description must not exceed 10000 bytes`; servers before 0.3.1 count the same bytes, but their messages say characters. A file flag checks its limit before sending anything.

## Long text from a file or standard input

Text with backticks, `$`, quotes, or several lines is hard to pass safely as a shell argument, and Windows limits a whole command line to 32,767 characters. Read it from a file instead, or pass `-` to read standard input:

```bash
s2d issues create --project control-plane --title "Plan the release" --description-file plan.md --acceptance-notes-file checks.md --json
generate-notes | s2d issues update --project control-plane --number 12 --acceptance-notes-file - --json
s2d issues comment --project control-plane --number 12 --body-file evidence.md --json
s2d api post projects/PROJECT_ID/work-items --data-file issue.json
```

| Flag | Commands | Limit |
| --- | --- | --- |
| `--description-file`, `--acceptance-notes-file` | `issues create`, `issues update` | 10,000 bytes each |
| `--description-file` | `projects create`, `milestones create`, `milestones update` | 2,000 bytes |
| `--body-file` | `issues comment` | 5,000 bytes |
| `--data-file` | `api post`, `api patch`, `api put` | 1 MiB |

The file must be UTF-8. The CLI removes a leading UTF-8 byte-order mark and converts CRLF line endings to LF, so text from Windows editors matches text typed in the web app. A file flag fails before any request when the file is missing, empty or blank, over the limit (the error names both sizes), UTF-16, not UTF-8, or contains a NUL byte. Windows PowerShell 5.1 writes UTF-16 for `>` and `Out-File` by default; use `Out-File -Encoding utf8` or `Set-Content -Encoding utf8` instead. It also pipes text to programs as ASCII, replacing other characters with `?`, unless you first run `$OutputEncoding = [Text.UTF8Encoding]::new($false)`; reading a file avoids this. A file flag cannot be combined with its inline flag, and only one flag in a command can read standard input. To clear a field, pass the inline flag an empty string, such as `--description ""`; an empty file or pipe never clears one.

## JSON contract

Successful JSON commands write exactly one JSON value plus a newline to stdout, without a success banner. Failures exit 1, write an `{"error":"…","status":403}` object to stderr, and omit `status` when no failing HTTP status is available. Flag parsing does not print extra prose before that error. Help remains readable text.

| Action | JSON result |
| --- | --- |
| `version` | `{"version":"…"}` |
| `whoami` | Complete user object |
| Organization/project/issue/label/milestone lists | Array of complete objects; `[]` when empty; follows all pages. `issues list --fields` keeps only the named fields, and `--limit` stops after that many issues |
| `issues show` | `{"item":{…},"activity":[…],"comments":[…]}`; the item and each comment include `url` from server 0.3.0 |
| Project create | Original API envelope `{"project":{…}}` |
| Issue create/update | Original API envelope `{"item":{…}}`, including `version`, and `milestone` and `assignee` summaries when set on server 0.2.0 or later, and `url` on server 0.3.0 or later; a stale `--if-version` fails with status 409 |
| Issue comment | Original API envelope `{"comment":{…}}`, including comment ID, author and timestamp, and `url` on server 0.3.0 or later |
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
