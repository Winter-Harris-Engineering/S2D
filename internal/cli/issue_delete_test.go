package cli

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestIssueDeleteRequiresConfirmationAndTargetsNumber(t *testing.T) {
	deleted := false
	runner, _, out := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects":
			writePlanningProject(w)
		case "/api/v1/projects/p/work-items":
			writePlanningItems(w)
		case "/api/v1/projects/p/work-items/by-number/1":
			// The CLI reads the issue by number, then deletes that number.
			if r.Method == http.MethodGet {
				writePlanningItem(w)
				return
			}
			if r.Method != http.MethodDelete {
				t.Errorf("method=%s", r.Method)
			}
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	for _, args := range [][]string{
		{"issues", "delete", "--project", "project", "--number", "1"},
		{"issues", "delete", "--project", "project", "--number", "1", "--confirm=false"},
		{"issues", "delete", "--project", "project", "--number", "0", "--confirm"},
		{"issues", "delete", "--project", "project", "--number", "1", "--confirm", "extra"},
		{"issues", "delete", "--project", "missing", "--number", "1", "--confirm"},
		{"issues", "delete", "--project", "project", "--number", "2", "--confirm"},
		{"issues", "delete", "--bad"},
	} {
		if err := runner.Run(context.Background(), args); err == nil {
			t.Fatalf("%v unexpectedly succeeded", args)
		}
	}
	if deleted {
		t.Fatal("deletion occurred without a valid confirmed target")
	}
	out.Reset()
	args := []string{"issues", "delete", "--project", "project", "--number", "1", "--confirm"}
	if err := runner.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if !deleted || !strings.Contains(out.String(), "Deleted #1 Issue") {
		t.Fatalf("deleted=%t output=%q", deleted, out.String())
	}
	deleted = false
	runner.Out = failedOutput{}
	if err := runner.Run(context.Background(), args); err == nil {
		t.Fatal("delete output failure was ignored")
	}
	if !deleted {
		t.Fatal("delete request was not sent")
	}
}

func TestIssueDeleteServerDenial(t *testing.T) {
	runner, _, out := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects":
			writePlanningProject(w)
		case "/api/v1/projects/p/work-items/by-number/1":
			if r.Method == http.MethodGet {
				writePlanningItem(w)
				return
			}
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	})
	if err := runner.Run(context.Background(), []string{"issues", "delete", "--project", "project", "--number", "1", "--confirm"}); err == nil {
		t.Fatal("server denial was ignored")
	}
	if out.Len() != 0 {
		t.Fatalf("false success output: %q", out.String())
	}
}
