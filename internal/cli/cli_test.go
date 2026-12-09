package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigureServerAndWhoAmI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "s2d", "apiVersion": "v1"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing bearer token")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"displayName": "Alex", "email": "alex@example.com", "role": "admin"}})
	}))
	defer server.Close()
	var out bytes.Buffer
	runner := New()
	runner.Out = &out
	runner.Err = &out
	runner.ConfigPath = filepath.Join(t.TempDir(), "nested", "config.json")
	if err := runner.Run(context.Background(), []string{"server", server.URL + "/"}); err != nil {
		t.Fatal(err)
	}
	config, err := runner.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	config.Token = "test-token"
	if err := runner.saveConfig(config); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runner.Run(context.Background(), []string{"whoami"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Alex <alex@example.com> (admin)") {
		t.Fatalf("unexpected output %q", out.String())
	}
}

func TestBrowserLoginFlow(t *testing.T) {
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/device/start":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"deviceCode": "device", "userCode": "ABCD-2345", "verificationUri": "https://verify.example", "verificationUriComplete": "https://verify.example?code=ABCD-2345", "expiresIn": 60, "interval": 1})
		case "/api/v1/auth/device/token":
			polls++
			if polls == 1 {
				w.WriteHeader(http.StatusPreconditionRequired)
				_ = json.NewEncoder(w).Encode(map[string]any{"detail": "authorization pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"accessToken": "issued-token"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.Err = &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	runner.OpenURL = func(value string) error {
		if !strings.Contains(value, "ABCD-2345") {
			t.Errorf("unexpected verification URL %q", value)
		}
		return nil
	}
	runner.Sleep = func(context.Context, time.Duration) error { return nil }
	if err := runner.saveConfig(Config{Server: server.URL}); err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background(), []string{"login"}); err != nil {
		t.Fatal(err)
	}
	config, err := runner.loadConfig()
	if err != nil || config.Token != "issued-token" {
		t.Fatalf("config = %+v, err = %v", config, err)
	}
}

func TestServerCandidatesAndUsageErrors(t *testing.T) {
	checks := []struct {
		input string
		first string
	}{
		{input: "localhost", first: "http://localhost:8080"},
		{input: "127.0.0.1", first: "http://127.0.0.1:8080"},
		{input: "10.1.2.3", first: "http://10.1.2.3:8080"},
		{input: "s2d.example.com", first: "https://s2d.example.com"},
		{input: "http://localhost:9090/", first: "http://localhost:9090"},
	}
	for _, check := range checks {
		candidates, err := serverCandidates(check.input)
		if err != nil || len(candidates) == 0 || candidates[0] != check.first {
			t.Fatalf("candidates for %q = %v, err = %v", check.input, candidates, err)
		}
	}
	for _, value := range []string{"ftp://example.com", "https://user@example.com", "https://example.com?q=1", "https://example.com/application", "example.com/application"} {
		if _, err := serverCandidates(value); err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
	}
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.Err = &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "missing.json")
	if err := runner.Run(context.Background(), []string{"whoami"}); err == nil {
		t.Fatal("expected missing config error")
	}
	if err := runner.Run(context.Background(), []string{"unknown"}); err == nil {
		t.Fatal("expected unknown command error")
	}
}

func TestOrganizationListingAndProjectCreation(t *testing.T) {
	var created map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing bearer token")
		}
		switch r.URL.Path {
		case "/api/v1/organizations":
			_ = json.NewEncoder(w).Encode(map[string]any{"organizations": []map[string]string{{"id": "org-id", "name": "Engineering", "slug": "engineering"}}})
		case "/api/v1/projects":
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected project method %s", r.Method)
			}
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"project": map[string]string{"id": "project-id", "name": created["name"]}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	runner := New()
	var out bytes.Buffer
	runner.Out = &out
	runner.Err = &out
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := runner.saveConfig(Config{Server: server.URL, Token: "test-token"}); err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background(), []string{"organizations", "list"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "engineering\tEngineering") {
		t.Fatalf("organization output = %q", out.String())
	}
	out.Reset()
	if err := runner.Run(context.Background(), []string{"projects", "create", "--organization", "engineering", "--name", "CLI Project"}); err != nil {
		t.Fatal(err)
	}
	if created["organizationId"] != "org-id" || created["name"] != "CLI Project" {
		t.Fatalf("project input = %+v", created)
	}
	if _, exists := created["slug"]; exists {
		t.Fatalf("project input exposed a user-controlled slug: %+v", created)
	}
	if !strings.Contains(out.String(), "Created CLI Project") {
		t.Fatalf("project output = %q", out.String())
	}
	if err := runner.Run(context.Background(), []string{"projects", "create", "--name", "No Org"}); err == nil || !strings.Contains(err.Error(), "--organization") {
		t.Fatalf("missing organization error = %v", err)
	}
}

func TestIssueWorkflows(t *testing.T) {
	var created map[string]any
	var updated map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing bearer token")
		}
		switch r.URL.Path {
		case "/api/v1/projects":
			_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]string{{"id": "project-id", "name": "s2d", "slug": "s2d", "currentRole": "owner"}}})
		case "/api/v1/projects/project-id/members":
			_ = json.NewEncoder(w).Encode(map[string]any{"members": []map[string]any{{"user": map[string]string{"id": "member-id", "displayName": "Project Owner", "email": "owner@example.com"}, "role": "owner"}}})
		case "/api/v1/projects/project-id/labels":
			_ = json.NewEncoder(w).Encode(map[string]any{"labels": []map[string]string{{"id": "label-id", "name": "feature"}}})
		case "/api/v1/projects/project-id/milestones":
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []map[string]string{{"id": "milestone-id", "title": "v1"}}})
		case "/api/v1/projects/project-id/work-items":
			if r.Method == http.MethodPost {
				if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
					t.Fatal(err)
				}
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "new-id", "number": 8, "title": created["title"], "status": created["status"], "priority": created["priority"], "assigneeId": created["assigneeId"]}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"id": "issue-id", "number": 7, "title": "Clean project UI", "description": "Remove noise", "status": "ready", "priority": "high", "assigneeId": "member-id", "acceptanceNotes": "Done means tested", "dueAt": "2026-10-01T12:00:00Z", "milestoneId": "milestone-id", "labels": []map[string]string{{"id": "label-id", "name": "feature"}}}}})
		case "/api/v1/health":
			// A 0.1.2 server replaces every field, so the CLI sends the whole issue.
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "service": "s2d", "apiVersion": "v1", "version": "0.1.2"})
		case "/api/v1/projects/project-id/work-items/by-number/7":
			_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "issue-id", "number": 7, "title": "Clean project UI", "description": "Remove noise", "status": "ready", "priority": "high", "assigneeId": "member-id", "acceptanceNotes": "Done means tested", "dueAt": "2026-10-01T12:00:00Z", "milestoneId": "milestone-id", "labels": []map[string]string{{"id": "label-id", "name": "feature"}}}})
		case "/api/v1/projects/project-id/work-items/issue-id":
			if r.Method != http.MethodPatch {
				t.Fatalf("unexpected issue method %s", r.Method)
			}
			if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
				t.Fatal(err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "issue-id", "number": 7, "title": updated["title"], "description": updated["description"], "status": updated["status"], "priority": updated["priority"], "assigneeId": updated["assigneeId"]}})
		case "/api/v1/projects/project-id/work-items/issue-id/activity":
			_ = json.NewEncoder(w).Encode(map[string]any{"activity": []map[string]any{{"actor": map[string]string{"displayName": "Project Owner", "email": "owner@example.com"}, "detail": "Created the issue", "createdAt": "2026-09-17T12:00:00Z"}}})
		case "/api/v1/projects/project-id/work-items/issue-id/comments":
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{"comment": map[string]string{"body": "Verified"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"comments": []map[string]any{{"author": map[string]string{"displayName": "Project Owner", "email": "owner@example.com"}, "body": "Looks good", "createdAt": "2026-09-17T13:00:00Z"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	runner := New()
	var out bytes.Buffer
	runner.Out = &out
	runner.Err = &out
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := runner.saveConfig(Config{Server: server.URL, Token: "test-token"}); err != nil {
		t.Fatal(err)
	}

	if err := runner.Run(context.Background(), []string{"issues", "list", "--project", "s2d"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "#7\tready\thigh\tProject Owner <owner@example.com>\tClean project UI") {
		t.Fatalf("issue list output = %q", out.String())
	}
	out.Reset()
	if err := runner.Run(context.Background(), []string{"issues", "show", "--project", "s2d", "--number", "7"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "#7 Clean project UI") || !strings.Contains(out.String(), "Project Owner <owner@example.com>\tCreated the issue") {
		t.Fatalf("issue show output = %q", out.String())
	}
	if !strings.Contains(out.String(), "Milestone: v1") || !strings.Contains(out.String(), "Looks good") || !strings.Contains(out.String(), "Labels: feature") {
		t.Fatalf("detailed issue output = %q", out.String())
	}
	out.Reset()
	if err := runner.Run(context.Background(), []string{"issues", "comment", "--project", "s2d", "--number", "7", "--body", "Verified"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Commented on #7") {
		t.Fatalf("issue comment output = %q", out.String())
	}

	out.Reset()
	if err := runner.Run(context.Background(), []string{"issues", "create", "--project", "s2d", "--title", "Add issue CLI", "--description", "Use s2d to manage itself", "--acceptance-notes", "All tests pass", "--due", "2026-10-01", "--milestone", "v1", "--labels", "feature", "--priority", "urgent", "--assignee", "owner@example.com"}); err != nil {
		t.Fatal(err)
	}
	if created["title"] != "Add issue CLI" || created["status"] != "backlog" || created["priority"] != "urgent" || created["assigneeId"] != "member-id" {
		t.Fatalf("created issue input = %+v", created)
	}
	if !strings.Contains(out.String(), "Created #8 Add issue CLI") {
		t.Fatalf("issue create output = %q", out.String())
	}

	out.Reset()
	if err := runner.Run(context.Background(), []string{"issues", "update", "--project", "s2d", "--number", "7", "--description", "", "--acceptance-notes", "Verified", "--due", "none", "--milestone", "none", "--labels", "none", "--status", "done", "--priority", "urgent", "--assignee", "none"}); err != nil {
		t.Fatal(err)
	}
	if updated["title"] != "Clean project UI" || updated["description"] != "" || updated["status"] != "done" || updated["priority"] != "urgent" || updated["assigneeId"] != "" {
		t.Fatalf("updated issue input = %+v", updated)
	}
	if !strings.Contains(out.String(), "Updated #7 Clean project UI (done, urgent)") {
		t.Fatalf("issue update output = %q", out.String())
	}

	if err := runner.Run(context.Background(), []string{"issues", "create", "--project", "s2d", "--title", "Invalid", "--status", "blocked"}); err == nil || !strings.Contains(err.Error(), "invalid status") {
		t.Fatalf("invalid status error = %v", err)
	}
	if err := runner.Run(context.Background(), []string{"issues", "update", "--project", "s2d", "--number", "7"}); err == nil || !strings.Contains(err.Error(), "at least one issue field") {
		t.Fatalf("empty update error = %v", err)
	}
}
