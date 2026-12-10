package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpAtEveryCommandLevel(t *testing.T) {
	runner := testRunner(t, nil)
	for command := range commandCatalog {
		parts := strings.Fields(command)
		for _, args := range [][]string{append(append([]string{}, parts...), "--help"), append([]string{"help"}, parts...)} {
			runner.Out.(*bytes.Buffer).Reset()
			if err := runner.Run(context.Background(), args); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
			if !strings.HasPrefix(runner.Out.(*bytes.Buffer).String(), "Usage: s2d ") {
				t.Fatalf("%v: missing usage", args)
			}
		}
	}
	for _, args := range [][]string{{"issues", "show", "--project", "missing", "--help"}, {"issues", "--help"}, {"issues", "list", "-h"}, {"api", "get", "/me", "--help"}} {
		if err := runner.Run(context.Background(), args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"help", "--help"}, {"help", "-h"}, {"--version", "--help"}, {"-V", "--help"}} {
		if err := runner.Run(context.Background(), args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"help", "unknown"}, {"issues", "unknown", "--help"}} {
		if err := runner.Run(context.Background(), args); err == nil {
			t.Fatalf("%v: unknown help path was accepted", args)
		}
	}
	runner.Out = failedOutput{}
	if err := runner.Run(context.Background(), []string{"help", "issues"}); err == nil {
		t.Fatal("help output failure was ignored")
	}
}

func readJSONRunner(t *testing.T, failPath string, empty bool) *Runner {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == failPath {
			http.Error(w, "unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		const base = "/api/v1/projects/p/work-items"
		switch r.URL.Path {
		case "/api/v1/me":
			fmt.Fprint(w, `{"user":{"id":"u","displayName":"Reader","email":"reader@s2d.test","role":"user"}}`)
		case "/api/v1/organizations":
			if empty {
				fmt.Fprint(w, `{"organizations":[]}`)
			} else {
				fmt.Fprint(w, `{"organizations":[{"id":"o","slug":"org","name":"Org","createdAt":"2026-10-21T00:00:00Z"}]}`)
			}
		case "/api/v1/projects":
			if empty {
				fmt.Fprint(w, `{"projects":[]}`)
			} else {
				fmt.Fprint(w, `{"projects":[{"id":"p","slug":"project","name":"Project","currentRole":"editor","createdAt":"2026-10-21T00:00:00Z"}]}`)
			}
		case base:
			if r.URL.Query().Get("status") != "ready" || r.URL.Query().Get("q") != "Issue" {
				t.Errorf("filters were not forwarded: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"items":[{"id":"i","number":1,"title":"Issue","status":"ready","priority":"high","creatorId":"u"}]}`)
		case base + "/by-number/1":
			fmt.Fprint(w, `{"item":{"id":"i","number":1,"title":"Issue","status":"ready","priority":"high","creatorId":"u"}}`)
		case base + "/i/activity":
			fmt.Fprint(w, `{"activity":[{"detail":"Created"}]}`)
		case base + "/i/comments":
			fmt.Fprint(w, `{"comments":[{"body":"First line\nSecond line"}]}`)
		case "/api/v1/projects/p/labels":
			if empty {
				fmt.Fprint(w, `{"labels":[]}`)
			} else {
				fmt.Fprint(w, `{"labels":[{"id":"l","name":"CLI","color":"#112233"}]}`)
			}
		case "/api/v1/projects/p/milestones":
			if empty {
				fmt.Fprint(w, `{"milestones":[]}`)
			} else {
				fmt.Fprint(w, `{"milestones":[{"id":"m","title":"Release","closed":false,"openCount":2,"doneCount":1}]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	runner := testRunner(t, nil)
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestReadCommandsJSON(t *testing.T) {
	runner := readJSONRunner(t, "", false)
	checks := []struct {
		args []string
		key  string
	}{
		{[]string{"version", "--json"}, "version"},
		{[]string{"whoami", "--json"}, "id"},
		{[]string{"organizations", "list", "--json"}, "createdAt"},
		{[]string{"projects", "list", "--json"}, "createdAt"},
		{[]string{"issues", "list", "--project", "project", "--query", "Issue", "--status", "ready", "--json"}, "creatorId"},
		{[]string{"issues", "show", "--project", "project", "--number", "1", "--json"}, "activity"},
		{[]string{"labels", "list", "--project", "project", "--json"}, "#112233"},
		{[]string{"milestones", "list", "--project", "project", "--json"}, "openCount"},
	}
	for _, check := range checks {
		out := runner.Out.(*bytes.Buffer)
		out.Reset()
		if err := runner.Run(context.Background(), check.args); err != nil {
			t.Fatalf("%v: %v", check.args, err)
		}
		if !json.Valid(out.Bytes()) || !strings.Contains(out.String(), check.key) {
			t.Fatalf("%v: invalid or incomplete JSON: %s", check.args, out.String())
		}
	}
	for _, args := range [][]string{{"whoami", "extra"}, {"organizations", "list", "extra"}, {"projects", "list", "extra"}, {"version", "extra"}, {"issues", "list", "--project", "project", "--status", "invalid", "--json"}} {
		if err := runner.Run(context.Background(), args); err == nil {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
	}
}

func TestEmptyJSONCollectionsAndReadFailures(t *testing.T) {
	runner := readJSONRunner(t, "", true)
	for _, args := range [][]string{{"organizations", "list", "--json"}, {"projects", "list", "--json"}} {
		out := runner.Out.(*bytes.Buffer)
		out.Reset()
		if err := runner.Run(context.Background(), args); err != nil || out.String() != "[]\n" {
			t.Fatalf("%v: output %q, error %v", args, out.String(), err)
		}
	}
	for _, path := range []string{"/api/v1/organizations", "/api/v1/projects"} {
		runner := readJSONRunner(t, path, false)
		args := []string{"organizations", "list", "--json"}
		if path == "/api/v1/projects" {
			args = []string{"projects", "list", "--json"}
		}
		if err := runner.Run(context.Background(), args); err == nil {
			t.Fatalf("%s failure was ignored", path)
		}
	}
	planning, _, closeServer := newPlanningFixture(t)
	defer closeServer()
	for _, args := range [][]string{{"labels", "list", "--project", "control-plane", "--json"}, {"milestones", "list", "--project", "control-plane", "--json"}} {
		out := planning.Out.(*bytes.Buffer)
		out.Reset()
		if err := planning.Run(context.Background(), args); err != nil || out.String() != "[]\n" {
			t.Fatalf("%v: output %q, error %v", args, out.String(), err)
		}
	}
	runner = readJSONRunner(t, "", false)
	runner.Out = failedOutput{}
	if err := runner.Run(context.Background(), []string{"version", "--json"}); err == nil {
		t.Fatal("JSON output failure was ignored")
	}
}

func TestIssueJSONFailurePaths(t *testing.T) {
	ctx := context.Background()
	for _, path := range []string{
		"/api/v1/projects/p/work-items/by-number/1",
		"/api/v1/projects/p/work-items/i/activity",
		"/api/v1/projects/p/work-items/i/comments",
	} {
		runner := readJSONRunner(t, path, false)
		if err := runner.Run(ctx, []string{"issues", "show", "--project", "project", "--number", "1", "--json"}); err == nil {
			t.Fatalf("%s failure was ignored", path)
		}
	}
	runner := configuredRunner(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/v1/projects" {
			return response(200, `{"projects":[{"id":"p","slug":"project"}]}`), nil
		}
		return response(200, `{"item":"invalid"}`), nil
	})
	if err := runner.Run(ctx, []string{"issues", "show", "--project", "project", "--number", "1", "--json"}); err == nil {
		t.Fatal("malformed issue detail was accepted")
	}
	runner = configuredRunner(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/v1/projects":
			return response(200, `{"projects":[{"id":"p","slug":"project"}]}`), nil
		case "/api/v1/projects/p/work-items/by-number/1":
			return response(200, `{"item":{"id":"i"}}`), nil
		default:
			return response(200, `{}`), nil
		}
	})
	if err := runner.Run(ctx, []string{"issues", "show", "--project", "project", "--number", "1", "--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runner.Out.(*bytes.Buffer).String(), `"activity":[]`) || !strings.Contains(runner.Out.(*bytes.Buffer).String(), `"comments":[]`) {
		t.Fatal("missing activity or comments should become empty arrays")
	}
}

func TestCommentBodyFile(t *testing.T) {
	var posted string
	runner, _, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects":
			writePlanningProject(w)
		case "/api/v1/projects/p/work-items/by-number/1":
			writePlanningItem(w)
		case "/api/v1/projects/p/work-items/i/comments":
			var body struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			posted = body.Body
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"comment":{"id":"c"}}`))
		default:
			http.NotFound(w, r)
		}
	})
	path := filepath.Join(t.TempDir(), "comment.md")
	args := []string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", path}
	write := func(content []byte) {
		t.Helper()
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range [][]string{
		{"issues", "comment", "--project", "project", "--number", "1"},
		{"issues", "comment", "--project", "project", "--number", "1", "--body", "inline", "--body-file", path},
		{"issues", "comment", "--project", "project", "--number", "1", "--body-file", path},
	} {
		if err := runner.Run(context.Background(), bad); err == nil {
			t.Fatalf("%v unexpectedly succeeded", bad)
		}
	}
	if err := runner.Run(context.Background(), []string{"issues", "comment", "--project", "project", "--number", "1", "--body-file", t.TempDir()}); err == nil {
		t.Fatal("directory was accepted as a comment file")
	}
	write(bytes.Repeat([]byte("x"), 5001))
	if err := runner.Run(context.Background(), args); err == nil {
		t.Fatal("oversize comment file was accepted")
	}
	write([]byte{0xff})
	if err := runner.Run(context.Background(), args); err == nil {
		t.Fatal("invalid UTF-8 comment file was accepted")
	}
	write([]byte(" \n "))
	if err := runner.Run(context.Background(), args); err == nil {
		t.Fatal("empty comment file was accepted")
	}
	write([]byte("First line\nSecond line\n"))
	if err := runner.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if posted != "First line\nSecond line\n" {
		t.Fatalf("posted comment = %q", posted)
	}
}
