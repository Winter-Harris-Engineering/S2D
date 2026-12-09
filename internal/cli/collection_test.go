package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestCollectPagesAndIssueResolution(t *testing.T) {
	runner, config, _ := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/projects/p1/work-items/by-number/101" {
			// One request finds an issue however deep it is in the project.
			_ = json.NewEncoder(w).Encode(map[string]any{"item": map[string]any{"id": "two", "number": 101, "title": "Deep issue"}})
			return
		}
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("limit=%q", r.URL.Query().Get("limit"))
		}
		key := "items"
		first := map[string]any{"id": "one", "number": 1, "title": "First"}
		second := map[string]any{"id": "two", "number": 101, "title": "Deep issue"}
		switch r.URL.Path {
		case "/api/v1/organizations":
			key, first, second = "organizations", map[string]any{"id": "o1", "slug": "first"}, map[string]any{"id": "o2", "slug": "second"}
		case "/api/v1/projects":
			key, first, second = "projects", map[string]any{"id": "p1", "slug": "first"}, map[string]any{"id": "p2", "slug": "second"}
		case "/api/v1/projects/p2/work-items":
			if r.URL.Query().Get("q") != "Deep" {
				t.Errorf("query=%q", r.URL.Query().Get("q"))
			}
		default:
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("cursor") == "next" {
			_ = json.NewEncoder(w).Encode(map[string]any{key: []any{second}, "page": map[string]any{"total": 2}})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{key: []any{first}, "page": map[string]any{"total": 2, "nextCursor": "next"}})
		}
	})
	ctx := context.Background()
	if organizations, err := runner.listOrganizations(ctx, config); err != nil || len(organizations) != 2 {
		t.Fatalf("organizations=%v err=%v", organizations, err)
	}
	if projects, err := runner.listProjects(ctx, config); err != nil || len(projects) != 2 {
		t.Fatalf("projects=%v err=%v", projects, err)
	}
	issues, err := collectPages[issueSummary](ctx, runner, config, "/api/v1/projects/p2/work-items", "items", url.Values{"q": {"Deep"}})
	if err != nil || len(issues) != 2 || issues[1].Number != 101 {
		t.Fatalf("issues=%v err=%v", issues, err)
	}
	issue, err := runner.resolveIssue(ctx, config, projectSummary{ID: "p1"}, 101)
	if err != nil || issue.ID != "two" {
		t.Fatalf("issue=%v err=%v", issue, err)
	}
}

func TestCollectPagesErrors(t *testing.T) {
	checks := []struct {
		name string
		body string
		code int
	}{
		{"request", "failure", http.StatusInternalServerError},
		{"items", `{"items":{},"page":{}}`, http.StatusOK},
		{"page", `{"items":[],"page":"invalid"}`, http.StatusOK},
		{"later page", `{"items":[],"page":{"nextCursor":"again"}}`, http.StatusOK},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			calls := 0
			runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) {
				calls++
				if check.name == "later page" && calls > 1 {
					http.Error(w, "failure", http.StatusInternalServerError)
					return
				}
				w.WriteHeader(check.code)
				_, _ = w.Write([]byte(check.body))
			})
			_, err := collectPages[issueSummary](context.Background(), runner, config, "/api/v1/issues", "items", url.Values{"q": {"search"}})
			if err == nil || (check.name == "later page" && calls != 2) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
	// A server without pagination metadata still works with older CLI fixtures.
	runner, config, _ := planningRunner(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"items":[]}`)) })
	items, err := collectPages[issueSummary](context.Background(), runner, config, "/api/v1/issues", "items", nil)
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}
