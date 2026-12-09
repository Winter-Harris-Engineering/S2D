package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// issueServer is a small S2D API for issue, filter, and text-file commands.
type issueServer struct {
	t           *testing.T
	version     string
	issueVer    int64
	fail        string // a "METHOD path" that answers 500
	requests    []string
	query       url.Values
	body        map[string]any
	rawBody     string
	memberships []map[string]any
}

func newIssueServer(t *testing.T, version string) (*issueServer, *Runner) {
	t.Helper()
	fake := &issueServer{t: t, version: version, issueVer: 4, memberships: []map[string]any{
		{"user": map[string]string{"id": "me-id", "displayName": "Me", "email": "me@example.com"}},
		{"user": map[string]string{"id": "alice-id", "displayName": "Alice", "email": "alice@example.com"}},
	}}
	server := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	runner := New()
	runner.Out, runner.Err = &bytes.Buffer{}, &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	return fake, runner
}

func (fake *issueServer) serve(w http.ResponseWriter, r *http.Request) {
	key := r.Method + " " + r.URL.Path
	fake.requests = append(fake.requests, key)
	if key == fake.fail {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "injected failure"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		data, _ := io.ReadAll(r.Body)
		fake.rawBody = string(data)
		fake.body = map[string]any{}
		_ = json.Unmarshal(data, &fake.body)
	}
	item := map[string]any{"id": "i", "number": 1, "title": "Issue", "description": "Kept", "status": "ready", "priority": "high", "version": fake.issueVer}
	const base = "/api/v1/projects/p"
	switch key {
	case "GET /api/v1/health":
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "s2d", "apiVersion": "v1", "version": fake.version})
	case "GET /api/v1/me":
		_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"id": "me-id"}})
	case "GET /api/v1/organizations":
		_ = json.NewEncoder(w).Encode(map[string]any{"organizations": []map[string]string{{"id": "o", "slug": "org", "name": "Org"}}})
	case "GET /api/v1/projects":
		_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]string{{"id": "p", "name": "Project", "slug": "project", "currentRole": "owner"}}})
	case "POST /api/v1/projects":
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"project": map[string]string{"id": "p2", "name": "New"}})
	case "GET " + base + "/members":
		_ = json.NewEncoder(w).Encode(map[string]any{"members": fake.memberships})
	case "GET " + base + "/labels":
		_ = json.NewEncoder(w).Encode(map[string]any{"labels": []map[string]string{{"id": "cli-id", "name": "cli"}, {"id": "docs-id", "name": "docs"}}})
	case "GET " + base + "/milestones":
		_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []map[string]string{{"id": "v1-id", "title": "v1"}}})
	case "POST " + base + "/milestones", "PATCH " + base + "/milestones/v1-id":
		_ = json.NewEncoder(w).Encode(map[string]any{"milestone": map[string]string{"id": "v1-id", "title": "v1"}})
	case "GET " + base + "/work-items":
		fake.query = r.URL.Query()
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{}, "page": map[string]any{"total": 0}})
	case "POST " + base + "/work-items":
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"item": item})
	case "GET " + base + "/work-items/by-number/1":
		_ = json.NewEncoder(w).Encode(map[string]any{"item": item})
	case "PATCH " + base + "/work-items/i":
		if requested, ok := fake.body["ifVersion"].(float64); ok && int64(requested) != fake.issueVer {
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": 409, "detail": fmt.Sprintf("issue #1 is at version %d, not %d", fake.issueVer, int64(requested)), "item": item})
			return
		}
		item["version"] = fake.issueVer + 1
		_ = json.NewEncoder(w).Encode(map[string]any{"item": item})
	case "POST " + base + "/work-items/i/comments", "POST /api/v1/anything":
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"comment": map[string]string{"id": "c"}})
	default:
		http.NotFound(w, r)
	}
}

func (fake *issueServer) sent(method, path string) bool {
	for _, request := range fake.requests {
		if request == method+" "+path {
			return true
		}
	}
	return false
}

func writeFile(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "text.md")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestIssueUpdateSendsOnlyTheGivenFields(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	if err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--status", "done"}); err != nil {
		t.Fatal(err)
	}
	if fake.rawBody != `{"status":"done"}` || !strings.Contains(runner.Out.(*bytes.Buffer).String(), "Updated #1") {
		t.Fatalf("partial update body = %s", fake.rawBody)
	}
	if fake.sent(http.MethodGet, "/api/v1/projects/p/work-items") {
		t.Fatal("the CLI listed the project to find one issue")
	}

	// Every field, with text from a file and from standard input.
	text := "Use `make test`, $HOME, \"double\" and 'single' quotes, C:\\path\\, and café ✓\n"
	descriptionFile := writeFile(t, append([]byte("\uFEFF"), []byte(strings.ReplaceAll(text, "\n", "\r\n"))...))
	runner.In = strings.NewReader("Checks from standard input\r\n")
	args := []string{"issues", "update", "--project", "project", "--number", "1", "--title", "Renamed", "--description-file", descriptionFile,
		"--acceptance-notes-file", "-", "--priority", "low", "--assignee", "me", "--due", "2026-12-01", "--milestone", "v1", "--labels", "cli,docs", "--if-version", "4", "--json"}
	if err := runner.Run(ctx, args); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"title": "Renamed", "description": text, "acceptanceNotes": "Checks from standard input\n", "priority": "low", "assigneeId": "me-id",
		"dueAt": "2026-12-01T12:00:00Z", "milestoneId": "v1-id", "labelIds": []any{"cli-id", "docs-id"}, "ifVersion": float64(4)}
	if fmt.Sprint(fake.body) != fmt.Sprint(want) {
		t.Fatalf("update body = %v\nwant %v", fake.body, want)
	}
	var result struct{ Item issueSummary }
	if err := json.Unmarshal(runner.Out.(*bytes.Buffer).Bytes()[strings.Index(runner.Out.(*bytes.Buffer).String(), "{"):], &result); err != nil || result.Item.Version != 5 {
		t.Fatalf("JSON result = %s, err = %v", runner.Out, err)
	}

	// Clearing values: none and empty strings.
	if err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--description", "", "--milestone", "none", "--labels", "none", "--assignee", "none", "--due", "none"}); err != nil {
		t.Fatal(err)
	}
	if fake.rawBody != `{"assigneeId":"","description":"","dueAt":"","labelIds":[],"milestoneId":""}` {
		t.Fatalf("clearing body = %s", fake.rawBody)
	}
}

func TestConditionalIssueUpdateConflicts(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--description", "Rewrite", "--if-version", "3"})
	if err == nil || !strings.Contains(err.Error(), "is at version 4, not 3") {
		t.Fatalf("stale human error = %v", err)
	}
	err = runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--description", "Rewrite", "--if-version", "3", "--json"})
	var structured *APIError
	if !errors.As(err, &structured) || structured.Status != http.StatusConflict || !strings.Contains(structured.Detail, "version 4") {
		t.Fatalf("stale JSON error = %#v", err)
	}
	for _, args := range [][]string{
		{"issues", "update", "--project", "project", "--number", "1", "--title", "X", "--if-version", "0"},
		{"issues", "update", "--project", "project", "--number", "1", "--if-version", "4"},
	} {
		fake.requests = nil
		if err := runner.Run(ctx, args); err == nil || len(fake.requests) != 0 {
			t.Fatalf("%v: err = %v, requests = %v", args, err, fake.requests)
		}
	}
}

func TestIssueCommandsWithAnOlderServer(t *testing.T) {
	fake, runner := newIssueServer(t, "0.1.2")
	ctx := context.Background()
	err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--title", "X", "--if-version", "4"})
	if err == nil || err.Error() != `--if-version requires S2D server 0.2.0 or later; `+mustConfig(t, runner).Server+` reports version "0.1.2"` || fake.sent(http.MethodPatch, "/api/v1/projects/p/work-items/i") {
		t.Fatalf("older server --if-version = %v", err)
	}
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--label", "cli"}); err == nil || !strings.Contains(err.Error(), "--label requires S2D server 0.2.0 or later") {
		t.Fatalf("older server --label = %v", err)
	}
	// Other filters already work with 0.1.2 servers.
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--priority", "high", "--milestone", "none"}); err != nil {
		t.Fatal(err)
	}
	// An older server replaces every field, so the CLI sends the whole issue.
	if err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--status", "done"}); err != nil {
		t.Fatal(err)
	}
	if fake.rawBody != `{"assigneeId":"","description":"Kept","priority":"high","status":"done","title":"Issue"}` {
		t.Fatalf("older server body = %s", fake.rawBody)
	}
	fake.version = "not-a-version"
	if supported, version, err := runner.serverSupports(ctx, mustConfig(t, runner), issueVersionsServer); supported || version != "not-a-version" || err != nil {
		t.Fatalf("unreadable version = %v %q %v", supported, version, err)
	}
	fake.fail = "GET /api/v1/health"
	for _, args := range [][]string{
		{"issues", "update", "--project", "project", "--number", "1", "--title", "X"},
		{"issues", "list", "--project", "project", "--label", "cli"},
	} {
		if err := runner.Run(ctx, args); err == nil || !strings.Contains(err.Error(), "injected failure") {
			t.Fatalf("%v with an unavailable health check = %v", args, err)
		}
	}
}

func mustConfig(t *testing.T, runner *Runner) Config {
	t.Helper()
	config, err := runner.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestIssueListFilters(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	args := []string{"issues", "list", "--project", "project", "--label", "CLI", "--milestone", "v1", "--assignee", "me", "--priority", "high",
		"--due", "overdue", "--status", "ready", "--query", "login", "--json"}
	if err := runner.Run(ctx, args); err != nil {
		t.Fatal(err)
	}
	want := url.Values{"label": {"cli-id"}, "milestone": {"v1-id"}, "assignee": {"me-id"}, "priority": {"high"}, "due": {"overdue"},
		"today": {time.Now().Format("2006-01-02")}, "status": {"ready"}, "q": {"login"}, "limit": {"100"}}
	if fake.query.Encode() != want.Encode() || strings.TrimSpace(runner.Out.(*bytes.Buffer).String()) != "[]" {
		t.Fatalf("filters = %s, want %s", fake.query.Encode(), want.Encode())
	}
	runner.Out.(*bytes.Buffer).Reset()
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--label", "none", "--milestone", "NONE", "--assignee", "unassigned", "--due", "upcoming"}); err != nil {
		t.Fatal(err)
	}
	if fake.query.Get("label") != "none" || fake.query.Get("milestone") != "none" || fake.query.Get("assignee") != "unassigned" || fake.query.Get("due") != "upcoming" {
		t.Fatalf("none filters = %s", fake.query.Encode())
	}
	if !strings.Contains(runner.Out.(*bytes.Buffer).String(), "No issues in Project match these filters") {
		t.Fatalf("empty filtered output = %q", runner.Out)
	}
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--assignee", "alice@example.com"}); err != nil || fake.query.Get("assignee") != "alice-id" {
		t.Fatalf("assignee by email = %s, err = %v", fake.query.Encode(), err)
	}
	for _, check := range []struct {
		args []string
		want string
	}{
		{[]string{"--label", "missing"}, `label "missing" was not found`},
		{[]string{"--milestone", "missing"}, `milestone "missing" was not found`},
		{[]string{"--assignee", "nobody@example.com"}, `assignee "nobody@example.com" is not an active project member`},
		{[]string{"--priority", "critical"}, `invalid priority "critical"`},
		{[]string{"--due", "soon"}, `invalid due filter "soon"`},
		{[]string{"--status", "closed"}, `invalid status "closed"`},
		{[]string{"extra"}, "usage: s2d issues list"},
	} {
		err := runner.Run(ctx, append([]string{"issues", "list", "--project", "project"}, check.args...))
		if err == nil || !strings.Contains(err.Error(), check.want) {
			t.Errorf("%v = %v, want %q", check.args, err, check.want)
		}
	}
	for _, failure := range []string{"GET /api/v1/projects/p/labels", "GET /api/v1/projects/p/milestones", "GET /api/v1/projects/p/members", "GET /api/v1/projects", "GET /api/v1/projects/p/work-items"} {
		fake.fail = failure
		if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--label", "cli", "--milestone", "v1", "--assignee", "me"}); err == nil {
			t.Errorf("failed %s was ignored", failure)
		}
	}
}

func TestAssigneeMe(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	if err := runner.Run(ctx, []string{"issues", "create", "--project", "project", "--title", "Mine", "--assignee", "ME"}); err != nil {
		t.Fatal(err)
	}
	if fake.body["assigneeId"] != "me-id" {
		t.Fatalf("create body = %v", fake.body)
	}
	fake.memberships = fake.memberships[1:]
	if err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--assignee", "me"}); err == nil || !strings.Contains(err.Error(), "you are not an active member of this project") {
		t.Fatalf("non-member me = %v", err)
	}
	fake.fail = "GET /api/v1/me"
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--assignee", "me"}); err == nil || !strings.Contains(err.Error(), "injected failure") {
		t.Fatalf("me lookup failure = %v", err)
	}
}

func TestTextFileFlags(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	text := "Line one with `backticks` and $VAR\nLine two: \"quotes\" 'too' \\ ünïcødé ✓\n"
	file := writeFile(t, []byte(text))
	nine := strings.Repeat("Nine kilobytes of design notes.\n", 288) // 9,216 bytes
	big := writeFile(t, []byte(nine))
	if err := runner.Run(ctx, []string{"issues", "create", "--project", "project", "--title", "From files", "--description-file", big, "--acceptance-notes-file", big}); err != nil {
		t.Fatal(err)
	}
	if fake.body["description"] != nine || fake.body["acceptanceNotes"] != nine {
		t.Fatal("9 KB description and acceptance notes did not arrive unchanged")
	}
	for _, command := range []struct {
		args []string
		key  string
	}{
		{[]string{"projects", "create", "--organization", "org", "--name", "New", "--description-file", file}, "description"},
		{[]string{"milestones", "create", "--project", "project", "--title", "v2", "--description-file", file}, "description"},
		{[]string{"milestones", "update", "--project", "project", "--milestone", "v1", "--description-file", file}, "description"},
		{[]string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", file}, "body"},
		{[]string{"issues", "update", "--project", "project", "--number", "1", "--acceptance-notes-file", file}, "acceptanceNotes"},
	} {
		if err := runner.Run(ctx, command.args); err != nil {
			t.Fatalf("%v: %v", command.args, err)
		}
		if fake.body[command.key] != text {
			t.Fatalf("%v sent %q", command.args, fake.body[command.key])
		}
	}
	runner.In = strings.NewReader("Comment from standard input")
	if err := runner.Run(ctx, []string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", "-"}); err != nil || fake.body["body"] != "Comment from standard input" {
		t.Fatalf("stdin comment = %v, %v", fake.body, err)
	}

	// The API commands send a file's JSON as the request body.
	jsonFile := writeFile(t, []byte("\uFEFF{\r\n  \"title\": \"From a file\"\r\n}\r\n"))
	for _, args := range [][]string{{"api", "post", "anything", "--data-file", jsonFile}, {"api", "post", "anything", "--data-file", "-"}} {
		runner.In = strings.NewReader(`{"title":"From standard input"}`)
		if err := runner.Run(ctx, args); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fake.rawBody, `"title"`) || fake.body["title"] == nil {
			t.Fatalf("%v sent %q", args, fake.rawBody)
		}
	}
	if err := runner.Run(ctx, []string{"api", "post", "anything", "--data-file", file}); err == nil || err.Error() != "--data-file must be valid JSON" {
		t.Fatalf("invalid JSON file = %v", err)
	}
	if err := runner.Run(ctx, []string{"api", "post", "anything", "--data", "{}", "--data-file", jsonFile}); err == nil || !strings.Contains(err.Error(), "--data and --data-file cannot be used together") {
		t.Fatalf("data and data-file = %v", err)
	}
	if err := runner.Run(ctx, []string{"api", "post", "anything", "--data", "{"}); err == nil || err.Error() != "--data must be valid JSON" {
		t.Fatalf("invalid inline JSON = %v", err)
	}
}

func TestTextFileFailuresHappenBeforeAnyRequest(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	directory := t.TempDir()
	over := writeFile(t, []byte(strings.Repeat("x", 10412)))
	far := writeFile(t, []byte(strings.Repeat("x", 20004)))
	file := writeFile(t, []byte("text"))
	create := []string{"issues", "create", "--project", "project", "--title", "T"}
	for _, check := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{append(create, "--description-file", over), "", "--description-file is 10,412 bytes; the limit is 10,000"},
		{append(create, "--description-file", far), "", "--description-file is more than 20,003 bytes; the limit is 10,000"},
		{append(create, "--description-file", writeFile(t, []byte("\xff\xfeU\x00T\x00F\x00"))), "", "--description-file is UTF-16 text; save it as UTF-8"},
		{append(create, "--description-file", writeFile(t, []byte("\xfe\xff\x00U"))), "", "is UTF-16 text"},
		{append(create, "--acceptance-notes-file", writeFile(t, []byte("U\x00T\x00F\x00"))), "", "--acceptance-notes-file contains a NUL byte"},
		{append(create, "--description-file", writeFile(t, []byte("caf\xe9"))), "", "--description-file is not UTF-8 text"},
		{append(create, "--description-file", writeFile(t, []byte(" \r\n\t"))), "", `--description-file is empty; to clear the field, pass --description "" instead`},
		{append(create, "--description-file", filepath.Join(directory, "missing.md")), "", "--description-file: open"},
		{append(create, "--description-file", directory), "", "--description-file: read"},
		{append(create, "--description-file", "-"), "", "--description-file is empty"},
		{append(create, "--description-file", file, "--description", "inline"), "", "--description and --description-file cannot be used together"},
		{append(create, "--description-file", "-", "--acceptance-notes-file", "-"), "text", "--description-file and --acceptance-notes-file both read standard input"},
		{[]string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", writeFile(t, []byte(strings.Repeat("y", 5001)))}, "", "--body-file is 5,001 bytes; the limit is 5,000"},
		{[]string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", "-"}, "\n", "--body-file is empty"},
		{[]string{"projects", "create", "--organization", "org", "--name", "N", "--description-file", writeFile(t, []byte(strings.Repeat("z", 2001)))}, "", "--description-file is 2,001 bytes; the limit is 2,000"},
		{[]string{"milestones", "update", "--project", "project", "--milestone", "v1", "--description-file", writeFile(t, []byte(""))}, "", `--description-file is empty; to clear the field, pass --description "" instead`},
		{[]string{"api", "patch", "anything", "--data-file", writeFile(t, []byte(""))}, "", "--data-file is empty"},
		{[]string{"issues", "update", "--project", "project", "--number", "1", "--description-file", over, "--json"}, "", "is 10,412 bytes"},
	} {
		fake.requests = nil
		runner.In = strings.NewReader(check.stdin)
		err := runner.Run(ctx, check.args)
		if err == nil || !strings.Contains(err.Error(), check.want) || len(fake.requests) != 0 {
			t.Errorf("%v: err = %v, requests = %v; want %q", check.args, err, fake.requests, check.want)
		}
	}
	// A JSON command reports the failure as a JSON error.
	err := runner.Run(ctx, []string{"issues", "update", "--project", "project", "--number", "1", "--description-file", over, "--json"})
	var structured *APIError
	if !errors.As(err, &structured) || structured.Status != 0 {
		t.Fatalf("JSON file error = %#v", err)
	}
	// Without standard input, - reads nothing.
	runner.In = nil
	if err := runner.Run(ctx, append(create, "--description-file", "-")); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("nil stdin = %v", err)
	}
	if got := groupDigits(1048576); got != "1,048,576" {
		t.Fatal(got)
	}
	if got := groupDigits(999); got != "999" {
		t.Fatal(got)
	}
}

func TestIssueLookupNamesTheMissingIssue(t *testing.T) {
	fake, runner := newIssueServer(t, "0.2.0")
	ctx := context.Background()
	for _, args := range [][]string{
		{"issues", "show", "--project", "project", "--number", "2", "--json"},
		{"issues", "update", "--project", "project", "--number", "2", "--title", "X", "--json"},
	} {
		err := runner.Run(ctx, args)
		var structured *APIError
		if !errors.As(err, &structured) || structured.Status != http.StatusNotFound || structured.Detail != "issue #2 was not found in Project" {
			t.Fatalf("%v = %#v", args, err)
		}
	}
	if !fake.sent(http.MethodGet, "/api/v1/projects/p/work-items/by-number/2") {
		t.Fatal("the issue was not read by number")
	}
}
