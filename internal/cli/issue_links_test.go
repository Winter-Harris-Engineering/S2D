package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Servers from 0.3.0 send each issue's and comment's link; for older servers
// the CLI builds the same links from its configured server address.
func TestIssueCommandsPrintLinks(t *testing.T) {
	for _, test := range []struct {
		name, version string
		links         bool
	}{{"server links", "0.3.0", true}, {"built links", "0.1.2", false}} {
		t.Run(test.name, func(t *testing.T) {
			item := map[string]any{"id": "i", "number": 1, "title": "Issue", "status": "ready", "priority": "high", "description": "", "labels": []any{}}
			comment := map[string]any{"id": "c", "body": "Done"}
			if test.links {
				item["url"] = "https://s2d.example.com/projects/p/issues/1"
				comment["url"] = "https://s2d.example.com/projects/p/issues/1#comment-c"
			}
			runner, config, out := planningRunner(t, func(w http.ResponseWriter, r *http.Request) {
				write := func(value any) { _ = json.NewEncoder(w).Encode(value) }
				switch r.URL.Path {
				case "/api/v1/health":
					write(map[string]string{"version": test.version})
				case "/api/v1/projects":
					writePlanningProject(w)
				case "/api/v1/projects/p/work-items", "/api/v1/projects/p/work-items/by-number/1", "/api/v1/projects/p/work-items/i":
					write(map[string]any{"item": item})
				case "/api/v1/projects/p/work-items/i/comments":
					write(map[string]any{"comment": comment, "comments": []any{}})
				case "/api/v1/projects/p/work-items/i/activity":
					write(map[string]any{"activity": []any{}})
				default:
					http.NotFound(w, r)
				}
			})
			issueLink, commentLink := config.Server+"/projects/p/issues/1", config.Server+"/projects/p/issues/1#comment-c"
			if test.links {
				issueLink, commentLink = item["url"].(string), comment["url"].(string)
			}
			ctx := context.Background()
			for _, run := range []struct {
				args []string
				want string
			}{
				{[]string{"issues", "create", "--project", "p", "--title", "Issue"}, "Created #1 Issue\n" + issueLink + "\n"},
				{[]string{"issues", "update", "--project", "p", "--number", "1", "--status", "ready"}, "Updated #1 Issue (ready, high)\n" + issueLink + "\n"},
				{[]string{"issues", "comment", "--project", "p", "--number", "1", "--body", "Done"}, "Commented on #1 Issue\n" + commentLink + "\n"},
			} {
				out.Reset()
				if err := runner.Run(ctx, run.args); err != nil || out.String() != run.want {
					t.Fatalf("%s: %v\n%q\nwant\n%q", strings.Join(run.args[:2], " "), err, out.String(), run.want)
				}
			}
			out.Reset()
			if err := runner.Run(ctx, []string{"issues", "show", "--project", "p", "--number", "1"}); err != nil || !strings.Contains(out.String(), "\nLink: "+issueLink+"\n") {
				t.Fatalf("issues show: %v\n%s", err, out.String())
			}
		})
	}
}
