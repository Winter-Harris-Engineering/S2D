package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

// readingServer serves one project for issues show and a paged issue list for
// issues list. Each test changes the fields it needs.
type readingServer struct {
	item       map[string]any
	activity   []map[string]any
	comments   []map[string]any
	members    []map[string]any
	milestones []map[string]any
	issues     int    // issues in the list, numbered from the highest down
	listItem   string // when set, the JSON of every listed item
	fail       string // a path that answers 500
	requests   []string
	url        string // the test server's address
}

func newReadingServer(t *testing.T) (*readingServer, *Runner) {
	t.Helper()
	fake := &readingServer{issues: 3}
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	fake.url = server.URL
	runner := New()
	runner.Out, runner.Err = &bytes.Buffer{}, &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	return fake, runner
}

func (fake *readingServer) serve(w http.ResponseWriter, r *http.Request) {
	fake.requests = append(fake.requests, r.URL.RequestURI())
	if r.URL.Path == fake.fail {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "injected failure"})
		return
	}
	const base = "/api/v1/projects/p"
	write := func(value any) { _ = json.NewEncoder(w).Encode(value) }
	switch r.URL.Path {
	case "/api/v1/projects":
		write(map[string]any{"projects": []map[string]string{{"id": "p", "name": "Project", "slug": "project"}}})
	case base + "/work-items/by-number/1":
		write(map[string]any{"item": fake.item})
	case base + "/work-items/i/activity":
		write(map[string]any{"activity": fake.activity})
	case base + "/work-items/i/comments":
		write(map[string]any{"comments": fake.comments})
	case base + "/members":
		write(map[string]any{"members": fake.members})
	case base + "/milestones":
		write(map[string]any{"milestones": fake.milestones})
	case base + "/work-items":
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		start, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		items := []json.RawMessage{}
		for index := start; index < fake.issues && len(items) < limit; index++ {
			number := fake.issues - index
			item := fmt.Sprintf(`{"id":"i%d","number":%d,"title":"Issue %d","status":"ready","priority":"high","labels":[]}`, number, number, number)
			if fake.listItem != "" {
				item = fake.listItem
			}
			items = append(items, json.RawMessage(item))
		}
		next := ""
		if end := start + len(items); end < fake.issues {
			next = strconv.Itoa(end)
		}
		write(map[string]any{"items": items, "page": map[string]any{"nextCursor": next, "total": fake.issues}})
	default:
		http.NotFound(w, r)
	}
}

func actor(name, email string) map[string]string {
	return map[string]string{"displayName": name, "email": email}
}

func useZone(t *testing.T, zone *time.Location) {
	t.Helper()
	previous := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = previous })
}

func TestIssueShowLayout(t *testing.T) {
	useZone(t, time.FixedZone("Test", -5*60*60))
	fake, runner := newReadingServer(t)
	fake.item = map[string]any{"id": "i", "number": 1, "title": "Show issues clearly", "status": "in_progress", "priority": "low",
		"description": "First paragraph\r\n\r\n- one\n  - nested\n", "acceptanceNotes": "Checks pass",
		"assigneeId": "a", "assignee": actor("Alice", "alice@example.com"), "milestoneId": "m", "milestone": map[string]any{"id": "m", "title": "v1"},
		"labels": []map[string]string{{"id": "l1", "name": "bug"}, {"id": "l2", "name": "cli"}}, "dueAt": "2026-12-31T12:00:00Z",
		"createdAt": "2026-12-08T21:22:54Z", "updatedAt": "2026-12-10T15:04:05Z", "version": 3, "url": "https://s2d.example.com/projects/p/issues/1"}
	// The server lists activity newest first; within one second its order is arbitrary.
	fake.activity = []map[string]any{
		{"action": "status", "detail": "Changed status from backlog to in_progress", "createdAt": "2026-12-10T15:04:05Z", "actor": actor("Bob", "bob@example.com")},
		{"action": "created", "detail": "Created the issue", "createdAt": "2026-12-08T21:22:54Z", "actor": actor("Bob", "bob@example.com")},
		{"action": "labels", "detail": "Changed labels", "createdAt": "2026-12-08T21:22:54Z", "actor": actor("Bob", "bob@example.com")},
	}
	fake.comments = []map[string]any{
		{"body": "Same second as creation", "createdAt": "2026-12-08T21:22:54Z", "author": actor("Alice", "alice@example.com")},
		{"body": "First line\nSecond line\n", "createdAt": "2026-12-09T10:00:00Z", "author": actor("Deleted user", "")},
	}
	if err := runner.Run(context.Background(), []string{"issues", "show", "--project", "p", "--number", "1"}); err != nil {
		t.Fatal(err)
	}
	want := "#1 Show issues clearly\n" +
		"Status: in_progress\nPriority: low\nAssignee: Alice <alice@example.com>\nMilestone: v1\nLabels: bug, cli\nDue: 2026-12-31\n" +
		"Creator: Bob <bob@example.com>\nCreated: 2026-12-08 16:22 -05:00\nUpdated: 2026-12-10 10:04 -05:00\n" +
		"Link: https://s2d.example.com/projects/p/issues/1\n" +
		"\nDescription:\n  First paragraph\n\n  - one\n    - nested\n" +
		"\nAcceptance notes:\n  Checks pass\n" +
		"\nActivity:\n" +
		"2026-12-08 16:22 -05:00\tBob <bob@example.com>\tCreated the issue\n" +
		"2026-12-08 16:22 -05:00\tBob <bob@example.com>\tChanged labels\n" +
		"2026-12-08 16:22 -05:00\tAlice <alice@example.com>\tCommented:\n  Same second as creation\n" +
		"2026-12-09 05:00 -05:00\tDeleted user\tCommented:\n  First line\n  Second line\n" +
		"2026-12-10 10:04 -05:00\tBob <bob@example.com>\tChanged status from backlog to in_progress\n"
	if got := runner.Out.(*bytes.Buffer).String(); got != want {
		t.Fatalf("issues show =\n%s\nwant\n%s", got, want)
	}
	for _, request := range fake.requests {
		if strings.Contains(request, "/members") || strings.Contains(request, "/milestones") {
			t.Fatalf("a server that names the assignee and milestone needs no lookup: %v", fake.requests)
		}
	}
}

// Servers before 0.2.0 send only IDs, so the CLI looks the names up.
func TestIssueShowNamesFromOlderServers(t *testing.T) {
	useZone(t, time.UTC)
	fake, runner := newReadingServer(t)
	fake.item = map[string]any{"id": "i", "number": 1, "title": "Older", "status": "ready", "priority": "medium", "description": " \n",
		"assigneeId": "a", "milestoneId": "m", "dueAt": "2026-12-31T09:30:00Z", "createdAt": "2026-12-08T21:22:54Z", "updatedAt": "2026-12-08T21:22:54Z"}
	fake.members = []map[string]any{{"user": map[string]string{"id": "b", "displayName": "Bob", "email": "bob@example.com"}}, {"user": map[string]string{"id": "a", "displayName": "Alice", "email": "alice@example.com"}}}
	fake.milestones = []map[string]any{{"id": "m", "title": "v1"}}
	ctx := context.Background()
	if err := runner.Run(ctx, []string{"issues", "show", "--project", "p", "--number", "1"}); err != nil {
		t.Fatal(err)
	}
	want := "#1 Older\nStatus: ready\nPriority: medium\nAssignee: Alice <alice@example.com>\nMilestone: v1\nDue: 2026-12-31 09:30 +00:00\n" +
		"Creator: Unknown\nCreated: 2026-12-08 21:22 +00:00\nUpdated: 2026-12-08 21:22 +00:00\n" +
		"Link: " + fake.url + "/projects/p/issues/1\n\nActivity:\n"
	if got := runner.Out.(*bytes.Buffer).String(); got != want {
		t.Fatalf("issues show =\n%s\nwant\n%s", got, want)
	}
	runner.Out.(*bytes.Buffer).Reset()
	fake.members = nil
	if err := runner.Run(ctx, []string{"issues", "show", "--project", "p", "--number", "1"}); err != nil || !strings.Contains(runner.Out.(*bytes.Buffer).String(), "Assignee: Unknown member\n") {
		t.Fatalf("former member: %v, %q", err, runner.Out.(*bytes.Buffer).String())
	}
	runner.Out.(*bytes.Buffer).Reset()
	delete(fake.item, "assigneeId")
	if err := runner.Run(ctx, []string{"issues", "show", "--project", "p", "--number", "1"}); err != nil || !strings.Contains(runner.Out.(*bytes.Buffer).String(), "Assignee: Unassigned\n") {
		t.Fatalf("unassigned: %v, %q", err, runner.Out.(*bytes.Buffer).String())
	}
	fake.item["assigneeId"] = "a"
	for _, path := range []string{"/api/v1/projects/p/members", "/api/v1/projects/p/milestones", "/api/v1/projects/p/work-items/i/activity", "/api/v1/projects/p/work-items/i/comments"} {
		fake.fail = path
		if err := runner.Run(ctx, []string{"issues", "show", "--project", "p", "--number", "1"}); err == nil || !strings.Contains(err.Error(), "injected failure") {
			t.Fatalf("%s failure: %v", path, err)
		}
	}
	if got := dueText("not a time"); got != "not a time" {
		t.Fatalf("dueText kept %q", got)
	}
}

func TestIssueListFieldsAndLimit(t *testing.T) {
	fake, runner := newReadingServer(t)
	fake.issues = 250
	ctx := context.Background()
	out := runner.Out.(*bytes.Buffer)
	run := func(args ...string) error {
		out.Reset()
		fake.requests = nil
		return runner.Run(ctx, append([]string{"issues", "list", "--project", "p"}, args...))
	}
	listRequests := func() []string {
		var result []string
		for _, request := range fake.requests {
			if strings.HasPrefix(request, "/api/v1/projects/p/work-items") {
				result = append(result, request)
			}
		}
		return result
	}

	if err := run("--json", "--fields", " number, Title ,status,number,", "--limit", "2"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != `[{"number":250,"title":"Issue 250","status":"ready"},{"number":249,"title":"Issue 249","status":"ready"}]`+"\n" {
		t.Fatalf("fields output = %s", got)
	}
	if got := listRequests(); len(got) != 1 || !strings.Contains(got[0], "limit=2") {
		t.Fatalf("--limit 2 requests = %v", got)
	}

	if err := run("--json", "--limit", "150"); err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 150 || items[149]["number"] != float64(101) || len(items[0]) != 6 {
		t.Fatalf("--limit 150 = %d items, %v", len(items), err)
	}
	if got := listRequests(); len(got) != 2 || !strings.Contains(got[0], "limit=100") || !strings.Contains(got[1], "limit=50") {
		t.Fatalf("--limit 150 requests = %v", got)
	}

	if err := run("--json"); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 250 || len(listRequests()) != 3 {
		t.Fatalf("without --limit, every page: %d items, %d requests, %v", len(items), len(listRequests()), err)
	}

	if err := run("--limit", "2"); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "#250\tready\thigh\tunassigned\tIssue 250\n#249\tready\thigh\tunassigned\tIssue 249\n" {
		t.Fatalf("human --limit output = %q", got)
	}

	// A field the server doesn't send, such as version from an older server, is left out.
	fake.issues = 1
	if err := run("--json", "--fields", "number,version"); err != nil || out.String() != `[{"number":1}]`+"\n" {
		t.Fatalf("missing field: %v, %s", err, out.String())
	}
	fake.listItem = `1`
	if err := run("--json", "--fields", "number"); err == nil {
		t.Fatal("an issue that isn't an object was accepted")
	}
	fake.listItem = ""
	fake.fail = "/api/v1/projects/p/work-items"
	if err := run("--json", "--fields", "number"); err == nil || !strings.Contains(err.Error(), "injected failure") {
		t.Fatalf("list failure: %v", err)
	}
	fake.fail = ""

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--json", "--fields", "number,size"}, `--fields names unknown issue field "size"; use id, projectId, number, title,`},
		{[]string{"--json", "--fields", " , "}, "--fields needs at least one issue field"},
		{[]string{"--fields", "number"}, "--fields applies to --json output"},
		{[]string{"--limit", "0"}, "--limit must be a positive whole number"},
		{[]string{"--limit", "-3", "--json"}, "--limit must be a positive whole number"},
		{[]string{"--limit", "many"}, "--limit must be a whole number; run s2d issues list --help"},
	} {
		if err := run(tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v: error %v, want %q", tc.args, err, tc.want)
		}
		if len(fake.requests) != 0 {
			t.Fatalf("%v sent requests before failing: %v", tc.args, fake.requests)
		}
	}
}

// The --fields names are exactly the fields of the server's issue object.
func TestIssueFieldsMatchTheServer(t *testing.T) {
	var names []string
	kind := reflect.TypeFor[core.WorkItem]()
	for index := range kind.NumField() {
		name, _, _ := strings.Cut(kind.Field(index).Tag.Get("json"), ",")
		names = append(names, name)
	}
	if !reflect.DeepEqual(names, issueFields) {
		t.Fatalf("issue fields = %v, server sends %v", issueFields, names)
	}
}

func TestFlagErrorsUseTwoDashes(t *testing.T) {
	runner := configuredRunner(t, func(request *http.Request) (*http.Response, error) {
		t.Errorf("a flag error sent %s %s", request.Method, request.URL)
		return nil, errors.New("unexpected request")
	})
	ctx := context.Background()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"issues", "list", "--label-name", "cli"}, "unknown flag --label-name; run s2d issues list --help"},
		{[]string{"issues", "list", "-bogus=1"}, "unknown flag --bogus; run s2d issues list --help"},
		{[]string{"issues", "create", "--project", "p", "--title"}, "--title needs a value; run s2d issues create --help"},
		{[]string{"issues", "show", "--number", "seven"}, "--number must be a whole number; run s2d issues show --help"},
		{[]string{"issues", "update", "--number=1", "--if-version", "1.5"}, "--if-version must be a whole number; run s2d issues update --help"},
		{[]string{"milestones", "update", "--milestone", "v1", "--closed=maybe"}, "--closed must be true or false; run s2d milestones update --help"},
		{[]string{"issues", "list", "-help"}, "flag: help requested; run s2d issues list --help"},
		{[]string{"issues", "list", "-=x"}, "bad flag syntax: -=x; run s2d issues list --help"},
	} {
		err := runner.Run(ctx, tc.args)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%v: error %v, want %q", tc.args, err, tc.want)
		}
		// JSON errors carry the same text. --json goes first, so no flag takes it as a value.
		var structured *APIError
		if err := runner.Run(ctx, append([]string{tc.args[0], tc.args[1], "--json"}, tc.args[2:]...)); !errors.As(err, &structured) || structured.Detail != tc.want {
			t.Fatalf("%v --json: error %v, want %q", tc.args, err, tc.want)
		}
	}
}
