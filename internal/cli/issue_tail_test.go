package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestFinalIssueCommandErrorPaths(t *testing.T) {
	ctx := context.Background()
	if err := New().commentIssue(ctx, Config{}, []string{"--bad"}); err == nil {
		t.Fatal("invalid comment flag accepted")
	}
	if err := New().commentIssue(ctx, Config{}, []string{"--number", "1", "--body", " \n "}); err == nil || err.Error() != "comment body must not be empty" {
		t.Fatalf("blank inline comment = %v", err)
	}
	base := func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/v1/projects":
			writePlanningProject(w)
			return true
		case "/api/v1/projects/p/work-items/by-number/1":
			_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "i", "number": 1, "title": "Issue", "status": "ready", "priority": "high", "milestoneId": "m"}})
			return true
		case "/api/v1/projects/p/work-items/i/activity":
			_ = json.NewEncoder(w).Encode(map[string]any{"activity": []any{}})
			return true
		}
		return false
	}
	t.Run("show comments", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			if !base(w, r) {
				http.Error(w, "failed", http.StatusInternalServerError)
			}
		})
		if err := runner.showIssue(ctx, config, []string{"--project", "project", "--number", "1"}); err == nil {
			t.Fatal("expected comments error")
		}
	})
	t.Run("show milestone", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			if base(w, r) {
				return
			}
			if r.URL.Path == "/api/v1/projects/p/work-items/i/comments" {
				_ = json.NewEncoder(w).Encode(map[string]any{"comments": []any{}})
				return
			}
			http.Error(w, "failed", http.StatusInternalServerError)
		})
		if err := runner.showIssue(ctx, config, []string{"--project", "project", "--number", "1"}); err == nil {
			t.Fatal("expected milestone lookup error")
		}
	})
	t.Run("create planning", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/projects" {
				writePlanningProject(w)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": []any{}})
		})
		if err := runner.createIssue(ctx, config, []string{"--project", "project", "--title", "Issue", "--milestone", "missing"}); err == nil {
			t.Fatal("missing create milestone accepted")
		}
	})
	t.Run("update planning", func(t *testing.T) {
		runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/projects":
				writePlanningProject(w)
			case "/api/v1/projects/p/work-items/by-number/1":
				_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "i", "number": 1, "title": "Issue", "status": "ready", "priority": "high", "milestoneId": "m"}})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"labels": []any{}})
			}
		})
		if err := runner.updateIssue(ctx, config, []string{"--project", "project", "--number", "1", "--labels", "missing"}); err == nil {
			t.Fatal("missing update label accepted")
		}
	})
}
