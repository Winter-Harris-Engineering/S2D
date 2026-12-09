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
)

func planningRunner(t *testing.T, handler http.HandlerFunc) (*Runner, Config, *bytes.Buffer) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	out := &bytes.Buffer{}
	runner := New()
	runner.Out, runner.Err = out, out
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	config := Config{Server: server.URL, Token: "token"}
	if err := runner.saveConfig(config); err != nil {
		t.Fatal(err)
	}
	return runner, config, out
}

func writePlanningProject(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]string{{"id": "p", "name": "Project", "slug": "project", "currentRole": "owner"}}})
}

func writePlanningItems(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"id": "i", "number": 1, "title": "Issue", "status": "ready", "priority": "high"}}})
}

func writePlanningItem(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "i", "number": 1, "title": "Issue", "status": "ready", "priority": "high", "version": 1}})
}

func TestPlanningHelpersAndErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("milestone empty", func(t *testing.T) {
		runner := New()
		if title, err := runner.milestoneTitle(ctx, Config{}, "p", ""); err != nil || title != "" {
			t.Fatalf("title=%q err=%v", title, err)
		}
	})
	t.Run("milestone request", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failed", http.StatusInternalServerError) })
		if _, err := runner.milestoneTitle(ctx, config, "p", "m"); err == nil {
			t.Fatal("expected milestone request error")
		}
	})
	t.Run("milestone missing", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []map[string]string{{"id": "other", "title": "Other"}}})
		})
		if title, err := runner.milestoneTitle(ctx, config, "p", "m"); err != nil || title != "" {
			t.Fatalf("title=%q err=%v", title, err)
		}
	})
	t.Run("comment arguments", func(t *testing.T) {
		if err := New().commentIssue(ctx, Config{}, nil); err == nil {
			t.Fatal("expected comment argument error")
		}
	})
	t.Run("comment project", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failed", http.StatusInternalServerError) })
		if err := runner.commentIssue(ctx, config, []string{"--project", "project", "--number", "1", "--body", "Body"}); err == nil {
			t.Fatal("expected project resolution error")
		}
	})
	t.Run("comment issue", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/projects" {
				writePlanningProject(w)
				return
			}
			http.Error(w, "failed", http.StatusInternalServerError)
		})
		if err := runner.commentIssue(ctx, config, []string{"--project", "project", "--number", "1", "--body", "Body"}); err == nil {
			t.Fatal("expected issue resolution error")
		}
	})
	t.Run("comment post", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/projects":
				writePlanningProject(w)
			case "/api/v1/projects/p/work-items/by-number/1":
				writePlanningItem(w)
			default:
				http.Error(w, "failed", http.StatusInternalServerError)
			}
		})
		if err := runner.commentIssue(ctx, config, []string{"--project", "project", "--number", "1", "--body", "Body"}); err == nil {
			t.Fatal("expected comment post error")
		}
	})
	t.Run("comment list", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failed", http.StatusInternalServerError) })
		if _, err := runner.listIssueComments(ctx, config, "p", "i"); err == nil {
			t.Fatal("expected comment list error")
		}
	})

	if due, err := normalizeDueDate("none"); err != nil || due != "" {
		t.Fatalf("none due=%q err=%v", due, err)
	}
	if due, err := normalizeDueDate("2026-10-01T09:30:00-04:00"); err != nil || due != "2026-10-01T13:30:00Z" {
		t.Fatalf("RFC3339 due=%q err=%v", due, err)
	}
	if _, err := normalizeDueDate("tomorrow"); err == nil {
		t.Fatal("invalid due date accepted")
	}
}

func TestResolvePlanningFieldErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("milestone request", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failed", http.StatusInternalServerError) })
		if _, _, err := runner.resolvePlanningFields(ctx, config, "p", "v1", ""); err == nil {
			t.Fatal("expected milestone request error")
		}
	})
	t.Run("milestone ambiguous", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []map[string]string{{"id": "1", "title": "v1"}, {"id": "2", "title": "V1"}}})
		})
		if _, _, err := runner.resolvePlanningFields(ctx, config, "p", "v1", ""); err == nil || !strings.Contains(err.Error(), "ambiguous") {
			t.Fatalf("ambiguous milestone error=%v", err)
		}
	})
	t.Run("milestone missing", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []any{}})
		})
		if _, _, err := runner.resolvePlanningFields(ctx, config, "p", "missing", ""); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("missing milestone error=%v", err)
		}
	})
	t.Run("label request", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "failed", http.StatusInternalServerError) })
		if _, _, err := runner.resolvePlanningFields(ctx, config, "p", "", "feature"); err == nil {
			t.Fatal("expected label request error")
		}
	})
	t.Run("label missing", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"labels": []any{}})
		})
		if _, _, err := runner.resolvePlanningFields(ctx, config, "p", "", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("missing label error=%v", err)
		}
	})
}

func TestIssueListFiltersAndNewFailurePaths(t *testing.T) {
	ctx := context.Background()
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects":
			writePlanningProject(w)
		case "/api/v1/projects/p/work-items":
			writePlanningItems(w)
		case "/api/v1/projects/p/members":
			_ = json.NewEncoder(w).Encode(map[string]any{"members": []any{}})
		default:
			http.NotFound(w, r)
		}
	}
	runner, config, out := planningRunner(t, handler)
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--query", "Issue", "--status", "ready"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "#1") {
		t.Fatalf("filtered output=%q", out.String())
	}
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--status", "invalid"}); err == nil {
		t.Fatal("invalid status accepted")
	}
	if err := runner.Run(ctx, []string{"issues"}); err == nil {
		t.Fatal("missing issue command accepted")
	}
	if err := runner.Run(ctx, []string{"issues", "unknown"}); err == nil {
		t.Fatal("unknown issue command accepted")
	}
	if err := runner.Run(ctx, []string{"issues", "list"}); err == nil {
		t.Fatal("missing project accepted")
	}
	if err := runner.Run(ctx, []string{"issues", "list", "--project", "project", "--bad"}); err == nil {
		t.Fatal("bad list flag accepted")
	}
	if err := runner.createIssue(ctx, config, []string{"--project", "project", "--title", "Issue", "--due", "invalid"}); err == nil {
		t.Fatal("invalid create due date accepted")
	}
	if err := runner.updateIssue(ctx, config, []string{"--project", "project", "--number", "1", "--due", "invalid"}); err == nil {
		t.Fatal("invalid update due date accepted")
	}
}
