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

type planningFixture struct {
	labels     []issueLabelSummary
	milestones []issueMilestoneSummary
	failMethod string
	failPath   string
}

func newPlanningFixture(t *testing.T) (*Runner, *planningFixture, func()) {
	t.Helper()
	fixture := &planningFixture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Error("missing bearer token")
		}
		if fixture.failMethod == r.Method && fixture.failPath == r.URL.Path {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"detail": "not allowed"})
			return
		}
		const base = "/api/v1/projects/project-id"
		switch {
		case r.URL.Path == "/api/v1/projects":
			_ = json.NewEncoder(w).Encode(map[string]any{"projects": []map[string]string{{"id": "project-id", "name": "Control Plane", "slug": "control-plane"}}})
		case r.URL.Path == base+"/labels" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"labels": fixture.labels})
		case r.URL.Path == base+"/labels" && r.Method == http.MethodPost:
			var input issueLabelSummary
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			input.ID = "label-id"
			fixture.labels = append(fixture.labels, input)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"label": input})
		case strings.HasPrefix(r.URL.Path, base+"/labels/") && r.Method == http.MethodDelete:
			fixture.labels = nil
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == base+"/milestones" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"milestones": fixture.milestones})
		case r.URL.Path == base+"/milestones" && r.Method == http.MethodPost:
			var input issueMilestoneSummary
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			input.ID = "milestone-id"
			fixture.milestones = append(fixture.milestones, input)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"milestone": input})
		case strings.HasPrefix(r.URL.Path, base+"/milestones/") && r.Method == http.MethodPatch:
			var input issueMilestoneSummary
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			input.ID = "milestone-id"
			fixture.milestones = []issueMilestoneSummary{input}
			_ = json.NewEncoder(w).Encode(map[string]any{"milestone": input})
		case strings.HasPrefix(r.URL.Path, base+"/milestones/") && r.Method == http.MethodDelete:
			fixture.milestones = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	runner := New()
	runner.Out = &bytes.Buffer{}
	runner.Err = &bytes.Buffer{}
	runner.ConfigPath = filepath.Join(t.TempDir(), "config.json")
	if err := runner.saveConfig(Config{Server: server.URL, Token: "token"}); err != nil {
		t.Fatal(err)
	}
	return runner, fixture, server.Close
}

func TestPlanningFieldCommands(t *testing.T) {
	runner, fixture, closeServer := newPlanningFixture(t)
	defer closeServer()
	ctx := context.Background()
	run := func(args ...string) string {
		t.Helper()
		out := runner.Out.(*bytes.Buffer)
		out.Reset()
		if err := runner.Run(ctx, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	if got := run("labels", "list", "--project", "control-plane"); !strings.Contains(got, "No labels in Control Plane") {
		t.Fatal(got)
	}
	if got := run("labels", "create", "--project", "control-plane", "--name", "Bug", "--color", "#ff0000"); !strings.Contains(got, "Created label Bug (label-id)") {
		t.Fatal(got)
	}
	if got := run("labels", "list", "--project", "control-plane"); !strings.Contains(got, "Bug\t#ff0000\tlabel-id") {
		t.Fatal(got)
	}
	if got := run("labels", "delete", "--project", "control-plane", "--label", "bug"); !strings.Contains(got, "Deleted label Bug") {
		t.Fatal(got)
	}
	if len(fixture.labels) != 0 {
		t.Fatal("label was not deleted")
	}
	if got := run("milestones", "list", "--project", "control-plane"); !strings.Contains(got, "No milestones in Control Plane") {
		t.Fatal(got)
	}
	if got := run("milestones", "create", "--project", "control-plane", "--title", "First release", "--description", "Ship", "--due", "2026-11-02"); !strings.Contains(got, "Created milestone First release (milestone-id)") {
		t.Fatal(got)
	}
	if got := run("milestones", "list", "--project", "control-plane"); !strings.Contains(got, "First release\topen\t2026-11-02\tmilestone-id") {
		t.Fatal(got)
	}
	if got := run("milestones", "update", "--project", "control-plane", "--milestone", "first release", "--title", "Release one", "--description", "", "--due", "none", "--closed"); !strings.Contains(got, "Updated milestone Release one (closed)") {
		t.Fatal(got)
	}
	if fixture.milestones[0].DueAt != "" || fixture.milestones[0].Description != "" || !fixture.milestones[0].Closed {
		t.Fatalf("update did not preserve explicit clears: %+v", fixture.milestones[0])
	}
	if got := run("milestones", "list", "--project", "control-plane"); !strings.Contains(got, "Release one\tclosed\t-\tmilestone-id") {
		t.Fatal(got)
	}
	if got := run("milestones", "update", "--project", "control-plane", "--milestone", "milestone-id", "--closed=false"); !strings.Contains(got, "(open)") {
		t.Fatal(got)
	}
	if got := run("milestones", "delete", "--project", "control-plane", "--milestone", "Release one"); !strings.Contains(got, "Deleted milestone Release one") {
		t.Fatal(got)
	}
	if len(fixture.milestones) != 0 {
		t.Fatal("milestone was not deleted")
	}
}

func TestPlanningFieldValidationAndServerFailures(t *testing.T) {
	runner, fixture, closeServer := newPlanningFixture(t)
	defer closeServer()
	ctx := context.Background()
	unconfigured := testRunner(t, nil)
	for _, args := range [][]string{{"labels", "list", "--project", "control-plane"}, {"milestones", "list", "--project", "control-plane"}} {
		if err := unconfigured.Run(ctx, args); err == nil {
			t.Errorf("%v accepted without login", args)
		}
	}
	for _, args := range [][]string{
		{"labels"}, {"milestones"}, {"labels", "unknown"}, {"milestones", "unknown"},
		{"labels", "list", "--unknown"}, {"milestones", "list", "--unknown"},
		{"labels", "list"}, {"milestones", "list"},
		{"labels", "list", "--project", "control-plane", "extra"}, {"milestones", "list", "--project", "control-plane", "extra"},
		{"labels", "create", "--project", "control-plane"}, {"labels", "delete", "--project", "control-plane"},
		{"milestones", "create", "--project", "control-plane"}, {"milestones", "update", "--project", "control-plane"},
		{"milestones", "delete", "--project", "control-plane"},
		{"milestones", "update", "--project", "control-plane", "--milestone", "missing"},
		{"milestones", "delete", "--project", "control-plane", "--milestone", "missing"},
		{"milestones", "list", "--project", "unavailable"},
		{"labels", "delete", "--project", "control-plane", "--label", "missing"},
		{"milestones", "create", "--project", "control-plane", "--title", "Bad date", "--due", "yesterday"},
	} {
		if err := runner.Run(ctx, args); err == nil {
			t.Errorf("%v unexpectedly succeeded", args)
		}
	}
	fixture.labels = []issueLabelSummary{{ID: "one", Name: "Duplicate"}, {ID: "two", Name: "duplicate"}}
	fixture.milestones = []issueMilestoneSummary{{ID: "one", Title: "Duplicate"}, {ID: "two", Title: "duplicate"}}
	for _, args := range [][]string{
		{"labels", "delete", "--project", "control-plane", "--label", "duplicate"},
		{"milestones", "delete", "--project", "control-plane", "--milestone", "duplicate"},
		{"milestones", "update", "--project", "control-plane", "--milestone", "one", "--due", "not-a-date"},
	} {
		if err := runner.Run(ctx, args); err == nil {
			t.Errorf("%v unexpectedly succeeded", args)
		}
	}
	fixture.labels = []issueLabelSummary{{ID: "label-id", Name: "Bug"}}
	fixture.milestones = []issueMilestoneSummary{{ID: "milestone-id", Title: "Release"}}
	for _, check := range []struct {
		method, path string
		args         []string
	}{
		{http.MethodGet, "/api/v1/projects", []string{"labels", "list", "--project", "control-plane"}},
		{http.MethodGet, "/api/v1/projects/project-id/labels", []string{"labels", "list", "--project", "control-plane"}},
		{http.MethodPost, "/api/v1/projects/project-id/labels", []string{"labels", "create", "--project", "control-plane", "--name", "Other", "--color", "#123456"}},
		{http.MethodGet, "/api/v1/projects/project-id/labels", []string{"labels", "delete", "--project", "control-plane", "--label", "Bug"}},
		{http.MethodDelete, "/api/v1/projects/project-id/labels/label-id", []string{"labels", "delete", "--project", "control-plane", "--label", "Bug"}},
		{http.MethodGet, "/api/v1/projects/project-id/milestones", []string{"milestones", "list", "--project", "control-plane"}},
		{http.MethodPost, "/api/v1/projects/project-id/milestones", []string{"milestones", "create", "--project", "control-plane", "--title", "Other"}},
		{http.MethodGet, "/api/v1/projects/project-id/milestones", []string{"milestones", "update", "--project", "control-plane", "--milestone", "Release", "--title", "Changed"}},
		{http.MethodPatch, "/api/v1/projects/project-id/milestones/milestone-id", []string{"milestones", "update", "--project", "control-plane", "--milestone", "Release", "--title", "Changed"}},
		{http.MethodGet, "/api/v1/projects/project-id/milestones", []string{"milestones", "delete", "--project", "control-plane", "--milestone", "Release"}},
		{http.MethodDelete, "/api/v1/projects/project-id/milestones/milestone-id", []string{"milestones", "delete", "--project", "control-plane", "--milestone", "Release"}},
	} {
		fixture.failMethod, fixture.failPath = check.method, check.path
		if err := runner.Run(ctx, check.args); err == nil {
			t.Errorf("%v: server failure ignored", check.args)
		}
	}
	fixture.failMethod, fixture.failPath = "", ""
	if got := milestoneDate("short"); got != "short" {
		t.Fatal(got)
	}
	if _, err := runner.resolveProject(ctx, Config{Server: "http://invalid"}, "missing"); err == nil {
		t.Fatal("unavailable project accepted")
	}
}
