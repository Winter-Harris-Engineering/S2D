package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func response(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func testRunner(t *testing.T, transport roundTripFunc) *Runner {
	t.Helper()
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.Err = &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if transport != nil {
		runner.HTTPClient = &http.Client{Transport: transport}
	}
	return runner
}

func configuredRunner(t *testing.T, transport roundTripFunc) *Runner {
	t.Helper()
	runner := testRunner(t, transport)
	if err := runner.saveConfig(Config{Server: "http://s2d.test", Token: "token"}); err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestRunDispatchAndCommandUsage(t *testing.T) {
	runner := testRunner(t, nil)
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		if err := runner.Run(context.Background(), args); err != nil {
			t.Fatalf("Run(%v): %v", args, err)
		}
	}
	if !strings.Contains(runner.Out.(*bytes.Buffer).String(), "s2d CLI") {
		t.Fatal("usage was not written")
	}

	checks := [][]string{
		{"server"}, {"server", "one", "two"}, {"login", "extra"}, {"login", "--unknown"},
		{"whoami", "extra"}, {"organizations"}, {"organizations", "show"},
		{"projects"}, {"issues"}, {"unknown"},
	}
	for _, args := range checks {
		if err := runner.Run(context.Background(), args); err == nil {
			t.Errorf("Run(%v) unexpectedly succeeded", args)
		}
	}
}

func TestServerDiscoveryFailuresAndCandidates(t *testing.T) {
	runner := testRunner(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Host {
		case "bad.test":
			return nil, errors.New("offline")
		case "wrong.test":
			return response(http.StatusOK, `{"status":"wrong"}`), nil
		default:
			return response(http.StatusInternalServerError, `{`), nil
		}
	})
	for _, value := range []string{"", ":", "ftp://example.com", "https://example.com/path", "https://u@example.com", "//", "example.com/path"} {
		if _, err := runner.discoverServer(context.Background(), value); err == nil {
			t.Errorf("discoverServer(%q) unexpectedly succeeded", value)
		}
	}
	for _, value := range []string{"https://bad.test", "https://wrong.test", "https://error.test"} {
		if _, err := runner.discoverServer(context.Background(), value); err == nil {
			t.Errorf("discoverServer(%q) unexpectedly succeeded", value)
		}
	}
	checks := map[string][]string{
		"localhost:9000":       {"http://localhost:9000", "https://localhost:9000"},
		"example.com:9000":     {"https://example.com:9000", "http://example.com:9000"},
		"[::1]":                {"http://[::1]:8080", "https://[::1]", "http://[::1]"},
		"203.0.113.7":          {"https://203.0.113.7", "http://203.0.113.7:8080", "http://203.0.113.7"},
		"service.localhost":    {"http://service.localhost:8080", "https://service.localhost", "http://service.localhost"},
		"https://example.com/": {"https://example.com"},
	}
	for input, want := range checks {
		got, err := serverCandidates(input)
		if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("serverCandidates(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
}

func TestSetServerErrorPaths(t *testing.T) {
	goodTransport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, `{"status":"ok","service":"s2d","apiVersion":"v1"}`), nil
	})
	runner := testRunner(t, goodTransport)
	if err := os.WriteFile(runner.ConfigPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runner.setServer(context.Background(), []string{"https://s2d.test"}); err == nil {
		t.Fatal("malformed existing config was accepted")
	}
	runner.ConfigPath = t.TempDir()
	if err := runner.setServer(context.Background(), []string{"https://s2d.test"}); err == nil {
		t.Fatal("config write failure was ignored")
	}
	if err := runner.setServer(context.Background(), []string{""}); err == nil {
		t.Fatal("discovery failure was ignored")
	}
	t.Run("save after discovery", func(t *testing.T) {
		configPath := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(configPath, []byte(`{"server":"old"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		mutating := testRunner(t, func(*http.Request) (*http.Response, error) {
			if err := os.Remove(configPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(configPath, 0o700); err != nil {
				t.Fatal(err)
			}
			return response(http.StatusOK, `{"status":"ok","service":"s2d","apiVersion":"v1"}`), nil
		})
		mutating.ConfigPath = configPath
		if err := mutating.setServer(context.Background(), []string{"https://s2d.test"}); err == nil {
			t.Fatal("save error was ignored")
		}
	})
}

func TestLoginErrorPaths(t *testing.T) {
	ctx := context.Background()
	t.Run("start", func(t *testing.T) {
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) { return response(500, `{"detail":"start failed"}`), nil })
		if err := runner.login(ctx, []string{"--no-browser"}); err == nil {
			t.Fatal("start error ignored")
		}
	})
	t.Run("browser sleep and interval", func(t *testing.T) {
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) {
			return response(http.StatusCreated, `{"deviceCode":"code","verificationUriComplete":"http://verify","expiresIn":60,"interval":0}`), nil
		})
		runner.OpenURL = func(string) error { return errors.New("no browser") }
		runner.Sleep = func(_ context.Context, duration time.Duration) error {
			if duration != 2*time.Second {
				t.Errorf("fallback interval = %v", duration)
			}
			return errors.New("stop")
		}
		if err := runner.login(ctx, nil); err == nil || !strings.Contains(err.Error(), "stop") {
			t.Fatalf("login error = %v", err)
		}
		if !strings.Contains(runner.Err.(*bytes.Buffer).String(), "Could not open") {
			t.Fatal("browser warning missing")
		}
	})
	t.Run("poll error", func(t *testing.T) {
		calls := 0
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response(201, `{"deviceCode":"code","expiresIn":60,"interval":1}`), nil
			}
			return nil, errors.New("network")
		})
		runner.Sleep = func(context.Context, time.Duration) error { return nil }
		if err := runner.login(ctx, []string{"--no-browser"}); err == nil {
			t.Fatal("poll error ignored")
		}
	})
	t.Run("unexpected success status", func(t *testing.T) {
		calls := 0
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response(201, `{"deviceCode":"code","expiresIn":60,"interval":1}`), nil
			}
			return response(http.StatusNoContent, ""), nil
		})
		runner.Sleep = func(context.Context, time.Duration) error { return nil }
		if err := runner.login(ctx, []string{"--no-browser"}); err == nil || !strings.Contains(err.Error(), "204") {
			t.Fatalf("login error = %v", err)
		}
	})
	t.Run("save token", func(t *testing.T) {
		calls := 0
		var configPath string
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response(201, `{"deviceCode":"code","expiresIn":60,"interval":1}`), nil
			}
			if err := os.Remove(configPath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(configPath, 0o700); err != nil {
				t.Fatal(err)
			}
			return response(200, `{"accessToken":"token"}`), nil
		})
		configPath = runner.ConfigPath
		runner.Sleep = func(context.Context, time.Duration) error { return nil }
		if err := runner.login(ctx, []string{"--no-browser"}); err == nil {
			t.Fatal("token save error ignored")
		}
	})
	t.Run("expired", func(t *testing.T) {
		runner := configuredRunner(t, func(*http.Request) (*http.Response, error) {
			return response(201, `{"deviceCode":"code","expiresIn":0}`), nil
		})
		if err := runner.login(ctx, []string{"--no-browser"}); err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("login error = %v", err)
		}
	})
}

func TestEmptyListingsAndCommandErrors(t *testing.T) {
	ctx := context.Background()
	empty := configuredRunner(t, func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/organizations":
			return response(200, `{"organizations":[]}`), nil
		case "/api/v1/projects":
			return response(200, `{"projects":[]}`), nil
		default:
			return response(500, `{"detail":"failed"}`), nil
		}
	})
	if err := empty.organizations(ctx, []string{"list"}); err != nil {
		t.Fatal(err)
	}
	if err := empty.projects(ctx, []string{"list"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list", "extra"}, {"create", "--bad"}, {"create", "--name", "x", "--organization", "missing"}, {"wat"}} {
		if err := empty.projects(ctx, args); err == nil {
			t.Errorf("projects(%v) unexpectedly succeeded", args)
		}
	}
	for _, args := range [][]string{{"wat"}, {"list"}, {"list", "--bad"}, {"list", "--project", "missing"}, {"create", "--bad"}, {"show", "--bad"}, {"update", "--bad"}} {
		if err := empty.issues(ctx, args); err == nil {
			t.Errorf("issues(%v) unexpectedly succeeded", args)
		}
	}
	if !strings.Contains(empty.Out.(*bytes.Buffer).String(), "No organizations") || !strings.Contains(empty.Out.(*bytes.Buffer).String(), "No projects") {
		t.Fatal("empty state output missing")
	}
}

func TestIssueEdgeAndFailurePaths(t *testing.T) {
	ctx := context.Background()
	base := func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/projects":
			return response(200, `{"projects":[{"id":"p","name":"Project","slug":"project","currentRole":"owner"}]}`), nil
		case "/api/v1/projects/p/work-items":
			return response(200, `{"items":[]}`), nil
		default:
			return response(500, `{"detail":"endpoint failure"}`), nil
		}
	}
	runner := configuredRunner(t, base)
	if err := runner.issues(ctx, []string{"list", "--project", "project"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runner.Out.(*bytes.Buffer).String(), "No issues") {
		t.Fatal("empty issue output missing")
	}

	usage := [][]string{
		{"show"}, {"show", "--project", "project", "--number", "0"},
		{"create"}, {"create", "--project", "project", "--title", " "},
		{"create", "--project", "project", "--title", "x", "--priority", "invalid"},
		{"update"}, {"update", "--project", "project", "--number", "1", "extra"},
	}
	for _, args := range usage {
		if err := runner.issues(ctx, args); err == nil {
			t.Errorf("issues(%v) unexpectedly succeeded", args)
		}
	}

	if _, err := runner.resolveIssue(ctx, Config{Server: "http://s2d.test", Token: "token"}, projectSummary{ID: "p", Name: "Project"}, 99); err == nil {
		t.Fatal("missing issue resolved")
	}
	if _, err := runner.resolveAssignee(ctx, Config{Server: "http://s2d.test", Token: "token"}, "p", "nobody@example.com"); err == nil {
		t.Fatal("unknown assignee resolved")
	}
	for _, selector := range []string{"", "none", "UNASSIGNED"} {
		if got, err := runner.resolveAssignee(ctx, Config{}, "p", selector); err != nil || got != "" {
			t.Errorf("resolveAssignee(%q) = %q, %v", selector, got, err)
		}
	}
	if err := validateIssueFields("done", "invalid"); err == nil {
		t.Fatal("invalid priority accepted")
	}
}

func TestCommandRequestFailuresAndAlternateOutputs(t *testing.T) {
	ctx := context.Background()
	config := Config{Server: "http://s2d.test", Token: "token"}
	failed := func(path string) roundTripFunc {
		return func(request *http.Request) (*http.Response, error) {
			if request.URL.Path == path {
				return response(500, `{"detail":"failed"}`), nil
			}
			switch request.URL.Path {
			case "/api/v1/organizations":
				return response(200, `{"organizations":[{"id":"o","slug":"org","name":"Org"}]}`), nil
			case "/api/v1/projects":
				return response(200, `{"projects":[{"id":"p","slug":"project","name":"Project","currentRole":"owner"}]}`), nil
			case "/api/v1/projects/p/work-items":
				return response(200, `{"items":[{"id":"i","number":1,"title":"Issue","description":"","status":"backlog","priority":"medium"}]}`), nil
			case "/api/v1/projects/p/work-items/by-number/1":
				return response(200, `{"item":{"id":"i","number":1,"title":"Issue","description":"","status":"backlog","priority":"medium"}}`), nil
			case "/api/v1/projects/p/work-items/by-number/99":
				return response(404, `{"detail":"resource not found"}`), nil
			case "/api/v1/projects/p/members":
				return response(200, `{"members":[]}`), nil
			case "/api/v1/projects/p/work-items/i/activity":
				return response(200, `{"activity":[]}`), nil
			default:
				return response(200, `{}`), nil
			}
		}
	}

	missingConfig := testRunner(t, nil)
	for _, call := range []func() error{
		func() error { return missingConfig.login(ctx, []string{"--no-browser"}) },
		func() error { return missingConfig.whoami(ctx, nil) },
		func() error { return missingConfig.organizations(ctx, []string{"list"}) },
		func() error { return missingConfig.projects(ctx, []string{"list"}) },
		func() error { return missingConfig.issues(ctx, []string{"list", "--project", "project"}) },
	} {
		if err := call(); err == nil {
			t.Fatal("command accepted missing configuration")
		}
	}

	for _, test := range []struct {
		name string
		path string
		call func(*Runner) error
	}{
		{"organizations", "/api/v1/organizations", func(r *Runner) error { return r.organizations(ctx, []string{"list"}) }},
		{"list organizations", "/api/v1/organizations", func(r *Runner) error { _, err := r.listOrganizations(ctx, config); return err }},
		{"projects list", "/api/v1/projects", func(r *Runner) error { return r.projects(ctx, []string{"list"}) }},
		{"list projects", "/api/v1/projects", func(r *Runner) error { _, err := r.listProjects(ctx, config); return err }},
		{"resolve project", "/api/v1/projects", func(r *Runner) error { _, err := r.resolveProject(ctx, config, "project"); return err }},
		{"project create organizations", "/api/v1/organizations", func(r *Runner) error {
			return r.projects(ctx, []string{"create", "--name", "X", "--organization", "org"})
		}},
		{"project create", "/api/v1/projects", func(r *Runner) error {
			return r.projects(ctx, []string{"create", "--name", "X", "--organization", "org"})
		}},
		{"issues list", "/api/v1/projects/p/work-items", func(r *Runner) error { return r.issues(ctx, []string{"list", "--project", "project"}) }},
		{"issue members", "/api/v1/projects/p/members", func(r *Runner) error { return r.issues(ctx, []string{"list", "--project", "project"}) }},
		{"show activity", "/api/v1/projects/p/work-items/i/activity", func(r *Runner) error {
			return r.showIssue(ctx, config, []string{"--project", "project", "--number", "1"})
		}},
		{"whoami", "/api/v1/me", func(r *Runner) error { return r.whoami(ctx, nil) }},
		{"create post", "/api/v1/projects/p/work-items", func(r *Runner) error {
			return r.createIssue(ctx, config, []string{"--project", "project", "--title", "X"})
		}},
		{"update patch", "/api/v1/projects/p/work-items/i", func(r *Runner) error {
			return r.updateIssue(ctx, config, []string{"--project", "project", "--number", "1", "--title", "X"})
		}},
		{"resolve issue", "/api/v1/projects/p/work-items/by-number/1", func(r *Runner) error { _, err := r.resolveIssue(ctx, config, projectSummary{ID: "p"}, 1); return err }},
		{"update version", "/api/v1/health", func(r *Runner) error {
			return r.updateIssue(ctx, config, []string{"--project", "project", "--number", "1", "--title", "X"})
		}},
		{"activity", "/api/v1/projects/p/work-items/i/activity", func(r *Runner) error { _, err := r.listIssueActivity(ctx, config, "p", "i"); return err }},
		{"assignee members", "/api/v1/projects/p/members", func(r *Runner) error { _, err := r.resolveAssignee(ctx, config, "p", "person"); return err }},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := configuredRunner(t, failed(test.path))
			if err := test.call(runner); err == nil {
				t.Fatal("request failure was ignored")
			}
		})
	}

	t.Run("resolution and edit branches", func(t *testing.T) {
		runner := configuredRunner(t, func(request *http.Request) (*http.Response, error) {
			switch request.URL.Path {
			case "/api/v1/projects":
				return response(200, `{"projects":[{"id":"p1","slug":"same","name":"One"},{"id":"p2","slug":"same","name":"Two"}]}`), nil
			default:
				return response(500, `{"detail":"failed"}`), nil
			}
		})
		if _, err := runner.resolveProject(ctx, config, "same"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
			t.Fatalf("ambiguous project error = %v", err)
		}
	})

	t.Run("list output variants and update title", func(t *testing.T) {
		var patched string
		runner := configuredRunner(t, func(request *http.Request) (*http.Response, error) {
			switch request.URL.Path {
			case "/api/v1/projects":
				return response(200, `{"projects":[{"id":"p","slug":"project","name":"Project","currentRole":"owner"}]}`), nil
			case "/api/v1/health":
				return response(200, `{"version":"0.1.2"}`), nil
			case "/api/v1/projects/p/work-items":
				return response(200, `{"items":[{"id":"i","number":1,"title":"Issue","status":"backlog","priority":"medium"},{"id":"j","number":2,"title":"Other","status":"ready","priority":"low","assigneeId":"gone"}]}`), nil
			case "/api/v1/projects/p/work-items/by-number/1":
				return response(200, `{"item":{"id":"i","number":1,"title":"Issue","status":"backlog","priority":"medium"}}`), nil
			case "/api/v1/projects/p/members":
				return response(200, `{"members":[]}`), nil
			case "/api/v1/projects/p/work-items/i":
				data, _ := io.ReadAll(request.Body)
				patched = string(data)
				return response(200, `{"item":{"number":1,"title":"Renamed","status":"backlog","priority":"medium"}}`), nil
			default:
				return response(500, `{"detail":"failed"}`), nil
			}
		})
		if err := runner.projects(ctx, []string{"list"}); err != nil {
			t.Fatal(err)
		}
		if err := runner.issues(ctx, []string{"list", "--project", "project"}); err != nil {
			t.Fatal(err)
		}
		if err := runner.updateIssue(ctx, config, []string{"--project", "project", "--number", "1", "--title", "Renamed"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(patched, `"title":"Renamed"`) || strings.Contains(patched, "acceptanceNotes") || strings.Contains(patched, "dueAt") || strings.Contains(patched, "milestoneId") || strings.Contains(patched, "labelIds") || !strings.Contains(runner.Out.(*bytes.Buffer).String(), "unknown member") {
			t.Fatalf("patched=%s output=%s", patched, runner.Out.(*bytes.Buffer).String())
		}
	})
	t.Run("invalid edits and failed prerequisites", func(t *testing.T) {
		runner := configuredRunner(t, failed("/never"))
		for _, args := range [][]string{
			{"update", "--project", "project", "--number", "1", "--status", "bad"},
			{"update", "--project", "missing", "--number", "1", "--title", "X"},
			{"show", "--project", "missing", "--number", "1"},
			{"create", "--project", "missing", "--title", "X"},
		} {
			if err := runner.issues(ctx, args); err == nil {
				t.Errorf("issues(%v) unexpectedly succeeded", args)
			}
		}
	})

	t.Run("missing issue and assignee", func(t *testing.T) {
		runner := configuredRunner(t, failed("/never"))
		for _, args := range [][]string{
			{"show", "--project", "project", "--number", "99"},
			{"update", "--project", "project", "--number", "99", "--title", "X"},
			{"create", "--project", "project", "--title", "X", "--assignee", "nobody"},
			{"update", "--project", "project", "--number", "1", "--assignee", "nobody"},
		} {
			if err := runner.issues(ctx, args); err == nil {
				t.Errorf("issues(%v) unexpectedly succeeded", args)
			}
		}
	})

	t.Run("empty members reaches missing assignee", func(t *testing.T) {
		runner := configuredRunner(t, failed("/never"))
		if _, err := runner.resolveAssignee(ctx, config, "p", "nobody"); err == nil || !strings.Contains(err.Error(), "not an active") {
			t.Fatalf("assignee error = %v", err)
		}
	})
}

func TestRequestAndConfigFailurePaths(t *testing.T) {
	ctx := context.Background()
	runner := testRunner(t, nil)
	if _, err := runner.requestStatus(ctx, Config{Server: "http://example.test"}, http.MethodPost, "/", make(chan int), nil); err == nil {
		t.Fatal("unencodable body accepted")
	}
	if _, err := runner.requestStatus(ctx, Config{Server: ":"}, http.MethodGet, "/", nil, nil); err == nil {
		t.Fatal("invalid URL accepted")
	}
	runner.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}
	if _, err := runner.requestStatus(ctx, Config{Server: "http://s2d.test"}, http.MethodGet, "/", nil, nil); err == nil {
		t.Fatal("transport error ignored")
	}

	for _, test := range []struct {
		status int
		body   string
		want   string
	}{
		{400, `{"detail":"specific"}`, "specific"},
		{500, `{`, "Internal Server Error"},
	} {
		runner.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(test.status, test.body), nil })}
		if _, err := runner.requestStatus(ctx, Config{Server: "http://s2d.test"}, http.MethodGet, "/", nil, nil); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("status %d error = %v", test.status, err)
		}
	}
	runner.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(428, ""), nil })}
	if err := runner.request(ctx, Config{Server: "http://s2d.test"}, http.MethodGet, "/", nil, nil); err == nil || !strings.Contains(err.Error(), "428") {
		t.Fatalf("request 428 error = %v", err)
	}
	runner.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return response(200, "not-json"), nil })}
	var output map[string]any
	if _, err := runner.requestStatus(ctx, Config{Server: "http://s2d.test"}, http.MethodGet, "/", nil, &output); err == nil {
		t.Fatal("invalid response JSON accepted")
	}
	runner.HTTPClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer token" || request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request headers = %v", request.Header)
		}
		return response(204, ""), nil
	})}
	if _, err := runner.requestStatus(ctx, Config{Server: "http://s2d.test", Token: "token"}, http.MethodPost, "/", map[string]string{"x": "y"}, &output); err != nil {
		t.Fatal(err)
	}

	missing := testRunner(t, nil)
	if _, err := missing.requireConfig(false); err == nil {
		t.Fatal("missing config accepted")
	}
	if err := os.WriteFile(missing.ConfigPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := missing.requireConfig(false); err == nil {
		t.Fatal("malformed config accepted")
	}
	if err := os.WriteFile(missing.ConfigPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := missing.requireConfig(false); err == nil {
		t.Fatal("empty server accepted")
	}
	if err := os.WriteFile(missing.ConfigPath, []byte(`{"server":"http://s2d.test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := missing.requireConfig(true); err == nil {
		t.Fatal("missing token accepted")
	}

	t.Setenv("S2D_CONFIG", filepath.Join(t.TempDir(), "override.json"))
	withoutPath := New()
	if path, err := withoutPath.configPath(); err != nil || path != os.Getenv("S2D_CONFIG") {
		t.Fatalf("configPath = %q, %v", path, err)
	}
	t.Setenv("S2D_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if path, err := withoutPath.configPath(); err != nil || !strings.HasSuffix(path, filepath.Join("s2d", "config.json")) {
		t.Fatalf("default configPath = %q, %v", path, err)
	}

	fileParent := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileParent, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner.ConfigPath = filepath.Join(fileParent, "config.json")
	if err := runner.saveConfig(Config{}); err == nil {
		t.Fatal("mkdir error ignored")
	}
	runner.ConfigPath = t.TempDir()
	if err := runner.saveConfig(Config{}); err == nil {
		t.Fatal("write error ignored")
	}

	t.Run("config path error", func(t *testing.T) {
		t.Setenv("S2D_CONFIG", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", "")
		// Windows finds the user config directory through %AppData%.
		t.Setenv("AppData", "")
		withoutPath := New()
		if _, err := withoutPath.configPath(); err == nil {
			t.Fatal("missing user config directory was accepted")
		}
		if _, err := withoutPath.loadConfig(); err == nil {
			t.Fatal("load ignored config path error")
		}
		if err := withoutPath.saveConfig(Config{}); err == nil {
			t.Fatal("save ignored config path error")
		}
	})
}

func TestSleepAndBrowserCommands(t *testing.T) {
	if name, args := browserCommandFor("darwin", "url"); name != "open" || len(args) != 1 {
		t.Fatalf("darwin command = %s %v", name, args)
	}
	if name, args := browserCommandFor("windows", "url"); name != "rundll32" || len(args) != 2 {
		t.Fatalf("windows command = %s %v", name, args)
	}
	if name, args := browserCommandFor("linux", "url"); name != "xdg-open" || len(args) != 1 {
		t.Fatalf("linux command = %s %v", name, args)
	}
	previous := browserCommand
	browserCommand = func(string, ...string) *exec.Cmd { return exec.Command("true") }
	t.Cleanup(func() { browserCommand = previous })
	if err := openBrowser("https://example.com"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled sleep = %v", err)
	}
	if err := sleepContext(context.Background(), time.Nanosecond); err != nil {
		t.Fatal(err)
	}
}
