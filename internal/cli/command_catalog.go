package cli

import "strings"

// The same option definitions drive parsing and help. Keep output contracts and
// examples beside the command, so adding a command does not hide its options.
type commandSpec struct {
	usage, summary, notes, output string
	options                       []commandOption
	examples                      []string
}

type commandOption struct{ name, kind, initial, description string }

var (
	projectOption = commandOption{"project", "string", "", "Project name, slug or ID; overrides the active project. Required if none is selected with s2d projects use"}
	numberOption  = commandOption{"number", "int", "", "Required positive project-local issue number"}
	jsonOption    = commandOption{"json", "bool", "", "Print one JSON result on stdout; failures use JSON on stderr and exit 1"}
	issueOptions  = []commandOption{
		{"title", "string", "", "Plain-text issue title, at most 200 bytes; required when creating"},
		{"description", "string", "", "Plain-text issue description, at most 10,000 bytes; an empty string clears it when updating"},
		{"description-file", "string", "", "Read the description from a UTF-8 file, or - for standard input; at most 10,000 bytes"},
		{"acceptance-notes", "string", "", "Plain-text completion criteria, at most 10,000 bytes; an empty string clears them when updating"},
		{"acceptance-notes-file", "string", "", "Read the acceptance notes from a UTF-8 file, or - for standard input; at most 10,000 bytes"},
		{"status", "string", "", "backlog, ready, in_progress, or done"},
		{"priority", "string", "", "low, medium, high, or urgent"},
		{"assignee", "string", "", "Project member email or ID, or me; none clears the assignment"},
		{"due", "string", "", "YYYY-MM-DD or RFC3339; none clears the due date"},
		{"milestone", "string", "", "Milestone title or ID; none clears it"},
		{"labels", "string", "", "Comma-separated label names or IDs; none clears all labels"},
	}
)

func issueCommandOptions(create bool) []commandOption {
	result := append([]commandOption{projectOption}, issueOptions...)
	if create {
		for i := range result {
			if result[i].name == "status" {
				result[i].initial = "backlog"
			}
			if result[i].name == "priority" {
				result[i].initial = "medium"
			}
		}
	} else {
		result = append(result, numberOption, commandOption{"if-version", "int", "", "Update only if the issue is still at this version, from issues show --json; requires S2D server 0.2.0 or later"})
	}
	return result
}

// Issue text is plain text until the web app renders Markdown, and the
// server's limits count bytes, not characters.
const plainTextNotes = "Issue text and comments are plain text: the web app shows them as written, with their line breaks, and does not render Markdown. Limits count bytes of UTF-8, so an accented letter takes 2 bytes, many symbols 3, and an emoji 4."

// Text file flags read UTF-8, or standard input for -, before any request.
const textFileNotes ="A file flag reads UTF-8 text, or standard input for -; only one flag can read standard input. It removes a UTF-8 byte-order mark, converts CRLF line endings to LF, and fails before any request when the file is empty, too long, not UTF-8, or contains a NUL byte. It cannot be combined with its inline flag."

func apiDataOptions() []commandOption {
	return []commandOption{
		{"data", "string", "", "JSON request body; quote it for your shell"},
		{"data-file", "string", "", "Read the JSON request body from a UTF-8 file, or - for standard input; at most 1 MiB"},
	}
}

var commandCatalog = map[string]commandSpec{
	"version": {
		usage:    "version [options]",
		summary:  "Show the product version.",
		notes:    "Aliases: --version and -V.",
		output:   `{"version":"…"}`,
		examples: []string{"s2d version --json"},
	},
	"server": {
		usage:    "server <domain-or-IP|URL> [options]",
		summary:  "Discover and select an S2D server.",
		notes:    "Accepts a bare host, IP, optional port, or http(s) origin. Verifies the S2D health identity before saving. Selecting a server clears the saved login and active project, even for the same server.",
		output:   `{"server":"…","authenticated":false}`,
		examples: []string{"s2d server s2d.example.com", "s2d server http://127.0.0.1:8080 --json"},
	},
	"login": {
		usage:    "login [options]",
		summary:  "Sign in by approving a device code in the browser.",
		options:  []commandOption{{"no-browser", "bool", "", "Print instructions without opening a browser"}},
		notes:    "Requires a selected server. In JSON mode, authorization_required and browser_open_failed events are JSON Lines on stderr; stdout contains only the final result. Tokens and internal device secrets are never printed.",
		output:   `{"server":"…","authenticated":true}`,
		examples: []string{"s2d login", "s2d login --no-browser --json"},
	},
	"whoami": {
		usage:    "whoami [options]",
		summary:  "Show the signed-in user.",
		output:   "The complete user object.",
		examples: []string{"s2d whoami --json"},
	},
	"update": {
		usage:    "update [options]",
		summary:  "Check or install a checksum-verified standalone CLI release.",
		options:  []commandOption{{"check", "bool", "", "Check availability without installing"}, {"version", "string", "", "Select a stable X.Y.Z or vX.Y.Z release; permits an explicit downgrade"}, {"release-api", "string", defaultReleaseAPI, "Release metadata base URL ending in /releases; HTTPS except loopback tests"}},
		notes:    "No S2D login is required. Updates only the CLI executable from CLI releases, which are released separately from the server. The newest release never downgrades automatically. Windows replacement is deferred until this process exits; pending does not mean replacement has completed.",
		output:   `{"currentVersion":"…","targetVersion":"…","status":"checked|unchanged|updated|pending"}; currentVersion is the version when this invocation began.`,
		examples: []string{"s2d update --check --json", "s2d update", "s2d update --version 0.1.0 --json"},
	},
	"organizations": {
		usage:   "organizations <command>",
		summary: "Inspect the organizations available to your account.",
	},
	"organizations list": {
		usage:    "organizations list [options]",
		summary:  "List all accessible organizations, following every page.",
		output:   "An array of complete organization objects, including [] when empty.",
		examples: []string{"s2d organizations list --json"},
	},
	"projects": {
		usage:   "projects <command>",
		summary: "List, create and select organization projects.",
	},
	"projects list": {
		usage:    "projects list [options]",
		summary:  "List all accessible projects and effective roles, following every page.",
		output:   "An array of complete project objects, including [] when empty.",
		examples: []string{"s2d projects list --json"},
	},
	"projects use": {
		usage:    "projects use <name-or-slug-or-id> [options]",
		summary:  "Select an optional active project for this server.",
		notes:    "This is the only command that selects a default. Names match case-insensitively; quote names with spaces. Ambiguous names/slugs require an ID. Access is checked before saving the immutable ID. Explicit --project overrides it without changing it. Selecting a server clears it.",
		output:   `{"server":"…","organization":{"id":"…","name":"…","slug":"…"},"project":{"id":"…","organizationId":"…","name":"…","slug":"…","currentRole":"…"}}`,
		examples: []string{`s2d projects use "Control Plane"`, "s2d projects use s2d --json"},
	},
	"projects current": {
		usage:    "projects current [options]",
		summary:  "Show the active project, organization and server.",
		notes:    "With no selection, succeeds without contacting a server. With a selection, requires login and rechecks access by ID; renamed projects show current names. A deleted/inaccessible or wrong-server selection fails without fallback.",
		output:   `{"server":"…","organization":{…},"project":{…}}; organization and project are null when unset, and server is empty when unconfigured.`,
		examples: []string{"s2d projects current", "s2d projects current --json"},
	},
	"projects clear": {
		usage:    "projects clear [options]",
		summary:  "Remove the optional active project without changing the server or login.",
		notes:    "Works offline, including for expired logins and unavailable projects. Repeating it is safe. Does not create a configuration file when no selection exists.",
		output:   `{"server":"…","organization":null,"project":null}`,
		examples: []string{"s2d projects clear", "s2d projects clear --json"},
	},
	"projects create": {
		usage:    "projects create --organization <slug-or-id> --name <name> [options]",
		summary:  "Create a project in an accessible organization.",
		options:  []commandOption{{"organization", "string", "", "Required organization slug or ID"}, {"name", "string", "", "Required project name, 2 to 100 bytes; the server generates its slug"}, {"description", "string", "", "Plain-text project description, at most 2,000 bytes"}, {"description-file", "string", "", "Read the description from a UTF-8 file, or - for standard input; at most 2,000 bytes"}},
		notes:    textFileNotes,
		output:   `The API response envelope: {"project":{…}}.`,
		examples: []string{`s2d projects create --organization engineering --name "Delivery" --json`},
	},
	"issues": {
		usage:   "issues <command>",
		summary: "Inspect and manage numbered project issues.",
	},
	"issues list": {
		usage:   "issues list [--project <name-or-slug-or-id>] [options]",
		summary: "List all matching issues, following every page.",
		options: []commandOption{projectOption, {"query", "string", "", "Search issue numbers, titles, descriptions, and acceptance notes"}, {"status", "string", "", "Filter by backlog, ready, in_progress, or done"},
			{"priority", "string", "", "Filter by low, medium, high, or urgent"},
			{"label", "string", "", "Filter by label name or ID, or none for issues without labels; requires S2D server 0.2.0 or later"},
			{"milestone", "string", "", "Filter by milestone title or ID, or none for issues without one"},
			{"assignee", "string", "", "Filter by project member email or ID, me, or unassigned"},
			{"due", "string", "", "overdue or upcoming, by your local calendar day; excludes done issues"},
			{"fields", "string", "", "With --json, keep only these comma-separated issue fields, such as number,title,status,priority,labels"},
			{"limit", "int", "", "Stop after this many matching issues, highest number first; by default every page is read"}},
		notes:    "Filters combine and apply to the whole project before paging. An unknown label, milestone, or assignee fails instead of listing nothing. --fields takes the API's field names: " + strings.Join(issueFields, ", ") + "; a field the server doesn't return is left out. Use --project or an optional active project selected with s2d projects use.",
		output:   "An array of complete issue objects, including [] when empty; with --fields, each object has only those fields.",
		examples: []string{`s2d issues list --project s2d --status ready --query "login" --json`, `s2d issues list --project s2d --label cli --milestone "Version one" --assignee me --json`, "s2d issues list --project s2d --priority high --due overdue", "s2d issues list --project s2d --status ready --json --fields number,title,status,priority,labels --limit 20"},
	},
	"issues show": {
		usage:    "issues show [--project <name-or-slug-or-id>] --number <number> [options]",
		summary:  "Show an issue with its comments and attributed activity.",
		options:  []commandOption{projectOption, numberOption},
		notes:    "Human output lists the issue's fields and its web link, then its description and acceptance notes indented under their headings, then activity and comments in one timeline, oldest first. Times are local; a due date set as a date shows as YYYY-MM-DD. Use --json for the exact text.",
		output:   `{"item":{…},"activity":[…],"comments":[…]}; the item and each comment include url, their web link, from server 0.3.0.`,
		examples: []string{"s2d issues show --project s2d --number 12 --json"},
	},
	"issues create": {
		usage:    "issues create [--project <name-or-slug-or-id>] --title <title> [options]",
		summary:  "Create a numbered issue with optional planning fields.",
		options:  issueCommandOptions(true),
		notes:    "Assignees must be eligible project members; labels and milestones must belong to this project. Date-only values use noon UTC. Human output prints the new issue's web link. " + plainTextNotes + " " + textFileNotes,
		output:   `The API response envelope: {"item":{…}}; from server 0.3.0, item.url is the issue's web link.`,
		examples: []string{`s2d issues create --project s2d --title "Improve login" --priority high --labels cli --json`, `s2d issues create --project s2d --title "Improve login" --description-file plan.md --acceptance-notes-file checks.md --json`},
	},
	"issues update": {
		usage:    "issues update [--project <name-or-slug-or-id>] --number <number> [options]",
		summary:  "Update an issue while preserving omitted fields.",
		options:  issueCommandOptions(false),
		notes:    "At least one changed field is required, and only the fields given are sent, so changes others made to other fields stay. Use none to clear optional references/dates and an empty string to clear description or acceptance notes. Date-only values use noon UTC. When you rewrite text based on an earlier read, pass that read's version with --if-version: if the issue changed since, nothing is written and the command fails, naming the current version (status 409 with --json). Human output prints the issue's web link. " + plainTextNotes + " " + textFileNotes,
		output:   `The API response envelope: {"item":{…}}, including the new version and, from server 0.3.0, url.`,
		examples: []string{"s2d issues update --project s2d --number 12 --status done --json", "s2d issues update --project s2d --number 12 --assignee none --labels none", "s2d issues update --project s2d --number 12 --description-file plan.md --if-version 4 --json"},
	},
	"issues comment": {
		usage:    "issues comment [--project <name-or-slug-or-id>] --number <number> (--body <text>|--body-file <path>) [options]",
		summary:  "Add a comment to a project issue.",
		options:  []commandOption{projectOption, numberOption, {"body", "string", "", "Nonblank plain-text comment, at most 5,000 bytes; mutually exclusive with --body-file"}, {"body-file", "string", "", "Read nonblank UTF-8 text from a file, or - for standard input; at most 5,000 bytes"}},
		notes:    "Human output prints the comment's web link, which opens the issue at the comment. " + plainTextNotes + " " + textFileNotes,
		output:   `The API response envelope: {"comment":{…}}; from server 0.3.0, comment.url is the comment's web link.`,
		examples: []string{"s2d issues comment --project s2d --number 12 --body-file evidence.txt --json"},
	},
	"issues delete": {
		usage:    "issues delete [--project <name-or-slug-or-id>] --number <number> --confirm [options]",
		summary:  "Permanently delete an issue and its discussion/activity.",
		options:  []commandOption{projectOption, numberOption, {"confirm", "bool", "", "Required confirmation of irreversible issue deletion"}},
		notes:    "Requires editor/owner/administrator access. No in-app undo; the issue number is never reused. --json does not bypass confirmation.",
		output:   `{"deleted":true,"resource":"issue","projectId":"…","id":"…","number":12}`,
		examples: []string{"s2d issues delete --project s2d --number 12 --confirm --json"},
	},
	"labels": {
		usage:   "labels <command>",
		summary: "List, create and remove project labels.",
	},
	"labels list": {
		usage:    "labels list [--project <name-or-slug-or-id>] [options]",
		summary:  "List the project's labels.",
		options:  []commandOption{projectOption},
		output:   "An array of complete label objects, including [] when empty.",
		examples: []string{"s2d labels list --project s2d --json"},
	},
	"labels create": {
		usage:    "labels create [--project <name-or-slug-or-id>] --name <name> --color <#RRGGBB> [options]",
		summary:  "Create a project label.",
		options:  []commandOption{projectOption, {"name", "string", "", "Required label name, 2 to 100 bytes"},{"color", "string", "", "Required six-digit hex color; quote #RRGGBB in the shell"}},
		output:   `The API response envelope: {"label":{…}}.`,
		examples: []string{`s2d labels create --project s2d --name reliability --color '#2563eb' --json`},
	},
	"labels delete": {
		usage:    "labels delete [--project <name-or-slug-or-id>] --label <name-or-id> [options]",
		summary:  "Delete a label and remove its references from issues.",
		options:  []commandOption{projectOption, {"label", "string", "", "Required label name or ID; use an ID if ambiguous"}},
		output:   `{"deleted":true,"resource":"label","projectId":"…","id":"…"}`,
		examples: []string{"s2d labels delete --project s2d --label obsolete --json"},
	},
	"milestones": {
		usage:   "milestones <command>",
		summary: "List and manage project milestones.",
	},
	"milestones list": {
		usage:    "milestones list [--project <name-or-slug-or-id>] [options]",
		summary:  "List milestones including whole-project progress counts.",
		options:  []commandOption{projectOption},
		output:   "An array of complete milestone objects, including [] when empty.",
		examples: []string{"s2d milestones list --project s2d --json"},
	},
	"milestones create": {
		usage:    "milestones create [--project <name-or-slug-or-id>] --title <title> [options]",
		summary:  "Create an open milestone.",
		options:  []commandOption{projectOption, {"title", "string", "", "Required milestone title, 2 to 100 bytes"}, {"description", "string", "", "Plain-text milestone description, at most 2,000 bytes"},{"description-file", "string", "", "Read the description from a UTF-8 file, or - for standard input; at most 2,000 bytes"}, {"due", "string", "", "YYYY-MM-DD or RFC3339; date-only values use noon UTC"}},
		notes:    textFileNotes,
		output:   `The API response envelope: {"milestone":{…}}.`,
		examples: []string{`s2d milestones create --project s2d --title "Version one" --due 2026-12-01 --json`},
	},
	"milestones update": {
		usage:    "milestones update [--project <name-or-slug-or-id>] --milestone <title-or-id> [options]",
		summary:  "Update a milestone while preserving omitted fields.",
		options:  []commandOption{projectOption, {"milestone", "string", "", "Required milestone title or ID; use an ID if ambiguous"}, {"title", "string", "", "New title, 2 to 100 bytes"}, {"description", "string", "", "New plain-text description, at most 2,000 bytes; an empty string clears it"},{"description-file", "string", "", "Read the new description from a UTF-8 file, or - for standard input; at most 2,000 bytes"}, {"due", "string", "", "YYYY-MM-DD, RFC3339, or none to clear; date-only uses noon UTC"}, {"closed", "bool", "", "Close with --closed; reopen with --closed=false"}},
		notes:    "At least one changed field is required. Boolean values use =true or =false, not a separate argument. " + textFileNotes,
		output:   `The API response envelope: {"milestone":{…}}.`,
		examples: []string{`s2d milestones update --project s2d --milestone "Version one" --closed --json`, `s2d milestones update --project s2d --milestone "Version one" --closed=false --due none`},
	},
	"milestones delete": {
		usage:    "milestones delete [--project <name-or-slug-or-id>] --milestone <title-or-id> [options]",
		summary:  "Delete a milestone and clear its references from issues.",
		options:  []commandOption{projectOption, {"milestone", "string", "", "Required milestone title or ID"}},
		output:   `{"deleted":true,"resource":"milestone","projectId":"…","id":"…"}`,
		examples: []string{`s2d milestones delete --project s2d --milestone "Version one" --json`},
	},
	"api": {
		usage:   "api <get|post|patch|put|delete> <resource-path> [options]",
		summary: "Call the native API using the selected server and current login.",
		notes:   "Always outputs JSON. Paths are relative to /api/v1, such as projects/PROJECT_ID. Omit the leading slash so Git Bash on Windows passes the path unchanged. Arbitrary hosts, redirects and dot segments are rejected. Consult docs/api.md for supported routes.",
	},
	"api get": {
		usage:    "api get <resource-path> [options]",
		summary:  "Read a native API resource.",
		output:   "Native JSON response. Collection responses include page cursors; follow page.nextCursor explicitly.",
		examples: []string{`s2d api get 'projects?limit=100'`},
	},
	"api post": {
		usage:    "api post <resource-path> [options]",
		summary:  "Create or invoke a native API resource.",
		options:  apiDataOptions(),
		notes:    textFileNotes,
		output:   "Native JSON response; null for HTTP 204. --json is optional because API commands always emit JSON.",
		examples: []string{`s2d api post projects/PROJECT_ID/labels --data '{"name":"CLI","color":"#0891b2"}'`, "s2d api post projects/PROJECT_ID/work-items --data-file issue.json"},
	},
	"api patch": {
		usage:    "api patch <resource-path> [options]",
		summary:  "Update a native API resource.",
		options:  apiDataOptions(),
		notes:    textFileNotes,
		output:   "Native JSON response; null for HTTP 204. --json is optional.",
		examples: []string{`s2d api patch projects/PROJECT_ID/work-items/ITEM_ID --data '{"title":"Revised"}'`},
	},
	"api put": {
		usage:    "api put <resource-path> [options]",
		summary:  "Set a native API resource or access grant.",
		options:  apiDataOptions(),
		notes:    textFileNotes,
		output:   "Native JSON response; null for HTTP 204. --json is optional.",
		examples: []string{`s2d api put projects/PROJECT_ID/members/USER_ID --data '{"role":"viewer"}'`},
	},
	"api delete": {
		usage:    "api delete <resource-path> [options]",
		summary:  "Delete a native API resource.",
		notes:    "The explicit delete method is the confirmation. Observe the route's authorization and permanence rules.",
		output:   "Native JSON response; null for HTTP 204. --json is optional.",
		examples: []string{"s2d api delete projects/PROJECT_ID/labels/LABEL_ID"},
	},
}
