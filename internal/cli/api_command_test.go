package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPICommandUsesNativeAuthenticatedTransport(t *testing.T) {
	methods := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("Accept") != "application/json" || r.URL.Path != "/api/v1/projects" {
			t.Errorf("unexpected request: %s %s auth=%q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		methods = append(methods, r.Method)
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("q") != "small team" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"projects":[]}`))
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["name"] != "Release" {
			t.Errorf("payload = %v, err = %v", payload, err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"project":{"name":"Release"}}`))
	}))
	defer server.Close()
	runner := New()
	output := &bytes.Buffer{}
	runner.Out = output
	runner.ConfigPath = t.TempDir() + "/config.json"
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		args []string
		want string
	}{
		{[]string{"api", "get", "/projects?q=small%20team"}, `{"projects":[]}`},
		{[]string{"api", "post", "/projects", "--data", `{"name":"Release"}`}, `{"project":{"name":"Release"}}`},
		{[]string{"api", "patch", "/projects", "--data", `{"name":"Release"}`}, `{"project":{"name":"Release"}}`},
		{[]string{"api", "put", "/projects", "--data", `{"name":"Release"}`}, `{"project":{"name":"Release"}}`},
		{[]string{"api", "delete", "/projects"}, `null`},
	}
	for _, check := range checks {
		output.Reset()
		if err := runner.Run(context.Background(), check.args); err != nil || strings.TrimSpace(output.String()) != check.want {
			t.Fatalf("args=%v output=%q err=%v", check.args, output.String(), err)
		}
	}
	if strings.Join(methods, ",") != "GET,POST,PATCH,PUT,DELETE" {
		t.Fatalf("methods = %v", methods)
	}
}

func TestAPICommandRejectsUnsafeOrInvalidInput(t *testing.T) {
	runner := New()
	runner.ConfigPath = t.TempDir() + "/config.json"
	for _, args := range [][]string{
		{"api"}, {"api", "get", "/projects", "--data"}, {"api", "get", "/projects", "--wrong", "{}"},
		{"api", "get", "/projects", "--data", "{}", "extra"}, {"api", "trace", "/projects"},
		{"api", "get", "https://other.example/projects"}, {"api", "get", "//other.example/projects"},
		{"api", "get", "/api/v1/projects"}, {"api", "get", "/projects/../users"},
		{"api", "get", "/projects/%2e%2e/users"}, {"api", "get", "/projects#fragment"},
		{"api", "get", "/projects\\users"}, {"api", "get", "/projects", "--data", "{}"},
		{"api", "delete", "/projects", "--data", "{}"}, {"api", "post", "/projects", "--data", "{"},
	} {
		err := runner.Run(context.Background(), args)
		var structured *APIError
		if !errors.As(err, &structured) || structured.Detail == "" || structured.Status != 0 {
			t.Fatalf("args=%v err=%v", args, err)
		}
	}
	if err := runner.Run(context.Background(), []string{"api", "get", "/projects"}); err == nil {
		t.Fatal("missing server configuration was accepted")
	}
}

func TestAPICommandAcceptsPathsWithoutLeadingSlash(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.ConfigPath = t.TempDir() + "/config.json"
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"api", "get", "projects/PROJECT_ID/members"},
		{"api", "get", "projects?q=small%20team"},
		{"api", "post", "projects/PROJECT_ID/labels", "--data", `{"name":"CLI"}`},
		{"api", "get", "/projects/PROJECT_ID/members"},
	} {
		if err := runner.Run(context.Background(), args); err != nil {
			t.Fatalf("args=%v err=%v", args, err)
		}
	}
	want := "GET /api/v1/projects/PROJECT_ID/members,GET /api/v1/projects?q=small%20team,POST /api/v1/projects/PROJECT_ID/labels,GET /api/v1/projects/PROJECT_ID/members"
	if got := strings.Join(requests, ","); got != want {
		t.Fatalf("requests = %s", got)
	}
}

func TestAPIPathExplainsShellRewrittenWindowsPaths(t *testing.T) {
	for _, value := range []string{"C:/Program Files/Git/projects/PROJECT_ID/members", `c:\Users\dev\projects`} {
		_, err := apiPath(value)
		if err == nil || !strings.Contains(err.Error(), "Windows file path") || !strings.Contains(err.Error(), "omit the leading slash") {
			t.Fatalf("value=%q err=%v", value, err)
		}
	}
	for _, value := range []string{
		"", "C:", "1:/projects", "mailto:team@example.com", "https://other.example/projects", "projects%zz",
		"api/v1/projects", "projects/../users", "projects/%2e%2e/users", `projects\users`, "projects#fragment",
	} {
		if path, err := apiPath(value); err == nil {
			t.Fatalf("value=%q was accepted as %q", value, path)
		}
	}
}

type failedOutput struct{}

func (failedOutput) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestAPICommandReportsServerAndOutputErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/forbidden":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"detail":"permission required"}`))
		case "/api/v1/broken":
			_, _ = w.Write([]byte(`{`))
		case "/api/v1/precondition":
			w.WriteHeader(http.StatusPreconditionRequired)
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.ConfigPath = t.TempDir() + "/config.json"
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		path   string
		status int
	}{
		{"/forbidden", http.StatusForbidden},
		{"/broken", http.StatusOK},
		{"/precondition", http.StatusPreconditionRequired},
	} {
		err := runner.Run(context.Background(), []string{"api", "get", check.path})
		var structured *APIError
		if !errors.As(err, &structured) || structured.Status != check.status || structured.Detail == "" {
			t.Fatalf("path=%s err=%v", check.path, err)
		}
	}
	runner.Out = failedOutput{}
	if err := runner.Run(context.Background(), []string{"api", "get", "/ok"}); err == nil || !strings.Contains(err.Error(), "output unavailable") {
		t.Fatalf("output error = %v", err)
	}
	server.Close()
	if err := runner.Run(context.Background(), []string{"api", "get", "/ok"}); err == nil || !strings.Contains(err.Error(), "connect to") {
		t.Fatalf("connection error = %v", err)
	}
}
