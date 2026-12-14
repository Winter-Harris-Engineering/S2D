package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDetailedHelpIsOfflineAndComplete(t *testing.T) {
	r := testRunner(t, func(*http.Request) (*http.Response, error) { t.Fatal("help contacted server"); return nil, nil })
	for key, spec := range commandCatalog {
		out := r.Out.(*bytes.Buffer)
		out.Reset()
		if err := r.Run(context.Background(), append([]string{"help"}, strings.Fields(key)...)); err != nil {
			t.Fatal(err)
		}
		help := out.String()
		if strings.Contains(help, "[fields]") {
			t.Fatalf("opaque help: %s", key)
		}
		if spec.output != "" {
			for _, want := range []string{"Options:", "\n  --json\n", "JSON output:", "Examples:", "\n  -h, --help\n"} {
				if !strings.Contains(help, want) {
					t.Fatalf("%s omits %q", key, want)
				}
			}
			checkOptionList(t, key, help)
		} else if !strings.Contains(help, "Commands:") {
			t.Fatalf("%s omits subcommands", key)
		}
	}
	for key, wants := range map[string][]string{
		"issues create":     {"--acceptance-notes string", "--assignee string", "--due string", "--labels string", "--milestone string", "in_progress", "urgent", `default "backlog"`, `default "medium"`, "title, at most 200 bytes", "description, at most 10,000 bytes", "criteria, at most 10,000 bytes", "does not render Markdown", "count bytes of UTF-8"},
		"issues update":     {"At least one", "none", "empty string", "preserving omitted", "--if-version int", "--description-file string", "--acceptance-notes-file string", "409", "Plain-text issue title", "does not render Markdown"},
		"milestones create": {"title, 2 to 100 bytes", "Plain-text milestone description, at most 2,000 bytes"},
		"milestones update": {"--closed=false", "none", "RFC3339", "New title, 2 to 100 bytes", "at most 2,000 bytes"},
		"projects create":   {"name, 2 to 100 bytes", "Plain-text project description, at most 2,000 bytes"},
		"labels create":     {"name, 2 to 100 bytes"},
		"update":            {"--check", "--version", "--release-api string", "Windows", "pending"},
		"server":            {"clears the saved login", "optional port"},
		"issues comment":    {"UTF-8", "plain-text comment, at most 5,000 bytes", "mutually exclusive", "standard input", "does not render Markdown"},
		"issues list":       {"-label", "-milestone", "-assignee", "-priority", "-due", "unassigned", "0.2.0"},
		"api post":          {"-data-file", "1 MiB"},
		"issues delete":     {"irreversible", "--json does not bypass"},
	} {
		r.Out.(*bytes.Buffer).Reset()
		if err := r.Run(context.Background(), append([]string{"help"}, strings.Fields(key)...)); err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(r.Out.(*bytes.Buffer).String(), want) {
				t.Fatalf("%s omits %q", key, want)
			}
		}
	}
	if err := r.Run(context.Background(), []string{"api", "GET", "/me", "--help"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(context.Background(), []string{"help", "issues", "create", "extra"}); err == nil {
		t.Fatal("help ignored extra path")
	}
	r.Out = failedOutput{}
	if err := r.Run(context.Background(), nil); err == nil {
		t.Fatal("root output error ignored")
	}
}

func mutationRunner(t *testing.T, fail bool) (*Runner, *[]string, *map[string]any) {
	t.Helper()
	calls := []string{}
	last := map[string]any{}
	r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.Method+" "+req.URL.Path)
		if req.Method == "GET" {
			switch req.URL.Path {
			case "/api/v1/organizations":
				return response(200, `{"organizations":[{"id":"o","slug":"org"}]}`), nil
			case "/api/v1/projects":
				return response(200, `{"projects":[{"id":"p","slug":"project","name":"Project"}]}`), nil
			case "/api/v1/health":
				return response(200, `{"status":"ok","service":"s2d","apiVersion":"v1","version":"0.2.0"}`), nil
			case "/api/v1/projects/p/work-items":
				return response(200, `{"items":[{"id":"i","number":7,"title":"Issue","status":"ready","priority":"medium"}]}`), nil
			case "/api/v1/projects/p/work-items/by-number/7":
				return response(200, `{"item":{"id":"i","number":7,"title":"Issue","status":"ready","priority":"medium","version":3}}`), nil
			case "/api/v1/projects/p/labels":
				return response(200, `{"labels":[{"id":"l","name":"Label","color":"#123456"}]}`), nil
			case "/api/v1/projects/p/milestones":
				return response(200, `{"milestones":[{"id":"m","title":"Milestone","closed":false}]}`), nil
			}
		}
		if fail {
			return response(403, `{"detail":"not allowed"}`), nil
		}
		if req.Method == "DELETE" {
			return response(204, ""), nil
		}
		if err := json.NewDecoder(req.Body).Decode(&last); err != nil {
			t.Fatal(err)
		}
		key, id := "item", "i"
		switch {
		case req.URL.Path == "/api/v1/projects":
			key, id = "project", "p"
		case strings.Contains(req.URL.Path, "/comments"):
			key, id = "comment", "c"
		case strings.Contains(req.URL.Path, "/labels"):
			key, id = "label", "l"
		case strings.Contains(req.URL.Path, "/milestones"):
			key, id = "milestone", "m"
		}
		return response(200, fmt.Sprintf(`{"%s":{"id":%q,"projectId":"p","number":7,"title":"Result","name":"Result","body":"Comment","status":"done","priority":"high","author":{"id":"u"},"createdAt":"2026-10-30T00:00:00Z","futureField":{"preserved":true}},"futureEnvelope":true}`, key, id)), nil
	})
	return r, &calls, &last
}

func TestAllMutationJSONResultsAndFailures(t *testing.T) {
	cases := []struct {
		args    []string
		key, id string
	}{
		{[]string{"projects", "create", "--organization", "org", "--name", "Project"}, "project", "p"},
		{[]string{"issues", "create", "--project", "project", "--title", "Issue"}, "item", "i"},
		{[]string{"issues", "update", "--project", "project", "--number", "7", "--status", "done"}, "item", "i"},
		{[]string{"issues", "comment", "--project", "project", "--number", "7", "--body", "Comment"}, "comment", "c"},
		{[]string{"labels", "create", "--project", "project", "--name", "Label", "--color", "#123456"}, "label", "l"},
		{[]string{"milestones", "create", "--project", "project", "--title", "Milestone"}, "milestone", "m"},
		{[]string{"milestones", "update", "--project", "project", "--milestone", "m", "--closed=false"}, "milestone", "m"},
	}
	for _, c := range cases {
		t.Run(strings.Join(c.args[:2], " "), func(t *testing.T) {
			for _, fail := range []bool{false, true} {
				r, calls, _ := mutationRunner(t, fail)
				err := r.Run(context.Background(), append(c.args, "--json"))
				out := r.Out.(*bytes.Buffer)
				if fail {
					var e *APIError
					if !errors.As(err, &e) || e.Status != 403 || out.Len() != 0 {
						t.Fatalf("error=%v output=%q", err, out)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				var result map[string]json.RawMessage
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				var object map[string]any
				if err := json.Unmarshal(result[c.key], &object); err != nil {
					t.Fatal(err)
				}
				if object["id"] != c.id || object["futureField"] == nil || result["futureEnvelope"] == nil {
					t.Fatalf("incomplete response: %s", out)
				}
				mutations := 0
				for _, call := range *calls {
					if !strings.HasPrefix(call, "GET ") {
						mutations++
					}
				}
				if mutations != 1 || r.Err.(*bytes.Buffer).Len() != 0 {
					t.Fatalf("calls=%v stderr=%s", calls, r.Err)
				}
			}
		})
	}
	for _, c := range []struct {
		resource, id string
		args         []string
	}{
		{"issue", "i", []string{"issues", "delete", "--project", "project", "--number", "7", "--confirm"}},
		{"label", "l", []string{"labels", "delete", "--project", "project", "--label", "l"}},
		{"milestone", "m", []string{"milestones", "delete", "--project", "project", "--milestone", "m"}},
	} {
		r, _, _ := mutationRunner(t, false)
		if err := r.Run(context.Background(), append(c.args, "--json")); err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		if err := json.Unmarshal(r.Out.(*bytes.Buffer).Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result["deleted"] != true || result["resource"] != c.resource || result["projectId"] != "p" || result["id"] != c.id {
			t.Fatal(result)
		}
		if c.resource == "issue" && result["number"] != float64(7) {
			t.Fatal(result)
		}
	}
}

func TestCommonOptionsNeverConsumeFieldValuesOrHideInvalidWrites(t *testing.T) {
	for _, body := range []string{"--help", "-h", "--json", "--json=false"} {
		r, _, last := mutationRunner(t, false)
		if err := r.Run(context.Background(), []string{"issues", "comment", "--project", "project", "--number", "7", "--body", body}); err != nil {
			t.Fatal(err)
		}
		if (*last)["body"] != body || !strings.HasPrefix(r.Out.(*bytes.Buffer).String(), "Commented") {
			t.Fatalf("value was treated as option: %q", body)
		}
	}
	for _, args := range [][]string{
		{"projects", "create", "--organization", "org", "--name", "Project", "extra", "--json"},
		{"projects", "create", "--organization", "org", "--json", "--name"},
		{"issues", "create", "--project", "project", "--json", "--title"},
		{"issues", "update", "--project", "project", "--number", "7", "--json"},
		{"issues", "delete", "--project", "project", "--number", "7", "--json"},
		{"issues", "create", "--project", "project", "--title", "Good", "--json", "--unknown"},
		{"milestones", "update", "--project", "project", "--milestone", "m", "--closed", "false", "--json"},
	} {
		r, calls, _ := mutationRunner(t, false)
		var e *APIError
		if err := r.Run(context.Background(), args); !errors.As(err, &e) {
			t.Fatalf("%v: %v", args, err)
		}
		for _, call := range *calls {
			if !strings.HasPrefix(call, "GET ") {
				t.Fatalf("invalid command mutated: %v", calls)
			}
		}
		if r.Out.(*bytes.Buffer).Len() != 0 || r.Err.(*bytes.Buffer).Len() != 0 {
			t.Fatal("error mixed output")
		}
	}
	r, _, _ := mutationRunner(t, false)
	for _, args := range [][]string{{"version", "--json=true"}, {"version", "--json=1"}, {"version", "--json=false"}, {"version", "--json", "--json=false"}} {
		r.Out.(*bytes.Buffer).Reset()
		if err := r.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"version", "--json=invalid"}, {"whoami", "--unknown", "--json"}, {"organizations", "list", "--unknown", "--json"}, {"projects", "list", "--unknown", "--json"}, {"server", "--unknown", "--json"}, {"api", "get", "/me", "--data", "{}", "--json"}, {"api", "get", "--json"}, {"api", "put", "/one", "/two", "--json"}} {
		if err := r.Run(context.Background(), args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	// A terminator makes subsequent switch-looking text positional, not help/JSON.
	r.Out.(*bytes.Buffer).Reset()
	err := r.Run(context.Background(), []string{"version", "--", "--help", "--json"})
	var structured *APIError
	if err == nil || errors.As(err, &structured) || r.Out.(*bytes.Buffer).Len() != 0 {
		t.Fatal("terminator ignored")
	}
	if key, depth := commandPath(nil); key != "" || depth != 0 {
		t.Fatal("empty command path")
	}
}

func TestJSONOperationalActionsAndOutputFailures(t *testing.T) {
	r := testRunner(t, func(req *http.Request) (*http.Response, error) {
		return response(200, `{"status":"ok","service":"s2d","apiVersion":"v1"}`), nil
	})
	if err := r.Run(context.Background(), []string{"server", "http://127.0.0.1:8080", "--json"}); err != nil {
		t.Fatal(err)
	}
	if got := r.Out.(*bytes.Buffer).String(); !json.Valid([]byte(got)) || strings.Contains(got, "token") {
		t.Fatal(got)
	}
	config, err := r.loadConfig()
	if err != nil || config.Token != "" {
		t.Fatalf("config: %v", err)
	}
	for _, failAt := range []int{0, 1, 2} {
		r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/start") {
				return response(201, `{"deviceCode":"internal-device-secret","userCode":"ABCD-1234","verificationUri":"https://s2d.test/device","verificationUriComplete":"https://s2d.test/device?code=ABCD-1234","expiresIn":60,"interval":1}`), nil
			}
			return response(200, `{"accessToken":"internal-access-secret"}`), nil
		})
		r.Sleep = func(context.Context, time.Duration) error { return nil }
		r.OpenURL = func(string) error { return errors.New("browser unavailable") }
		if failAt > 0 {
			r.Err = &failAfterWrites{remaining: failAt - 1}
		}
		err := r.Run(context.Background(), []string{"login", "--json"})
		if failAt > 0 {
			if err == nil {
				t.Fatal("ignored event output failure")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		stdout, stderr := r.Out.(*bytes.Buffer).String(), r.Err.(*bytes.Buffer).String()
		if !json.Valid([]byte(stdout)) || strings.Contains(stdout+stderr, "internal-") {
			t.Fatalf("invalid/sensitive output %s %s", stdout, stderr)
		}
		lines := strings.Split(strings.TrimSpace(stderr), "\n")
		if len(lines) != 2 {
			t.Fatal(stderr)
		}
		for _, line := range lines {
			if !json.Valid([]byte(line)) {
				t.Fatal(line)
			}
		}
		if cfg, err := r.loadConfig(); err != nil || cfg.Token != "internal-access-secret" {
			t.Fatalf("login not persisted: %v", err)
		}
	}
	r, _, _ = mutationRunner(t, false)
	r.Out = failedOutput{}
	if err := r.Run(context.Background(), []string{"issues", "create", "--project", "project", "--title", "Issue", "--json"}); err == nil {
		t.Fatal("ignored JSON output failure")
	}
	bad := configuredRunner(t, func(*http.Request) (*http.Response, error) { return response(200, `{"item":"wrong shape"}`), nil })
	var output struct{ Item struct{ ID string } }
	if _, err := bad.mutation(context.Background(), Config{}, "POST", "/resource", nil, &output, false); err == nil {
		t.Fatal("ignored human response decoding failure")
	}
}

type failAfterWrites struct{ remaining int }

func (w *failAfterWrites) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		return 0, io.ErrClosedPipe
	}
	w.remaining--
	return len(p), nil
}

func TestUpdateJSONStatesMatchActualOutcome(t *testing.T) {
	for _, state := range []string{"checked", "unchanged", "updated", "pending"} {
		t.Run(state, func(t *testing.T) {
			f := newUpdateFixture(t)
			r, out, target := fixtureRunner(t, f)
			args := []string{"update", "--release-api", f.base, "--json"}
			if state == "checked" {
				args = append(args, "--check")
			}
			if state == "unchanged" {
				f.tag = "v1.0.1"
			}
			original := updateReplace
			t.Cleanup(func() { updateReplace = original })
			if state == "pending" {
				updateReplace = func(string, string) (bool, error) { return true, nil }
			}
			if err := r.Run(context.Background(), args); err != nil {
				t.Fatal(err)
			}
			var result map[string]string
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result["status"] != state || result["currentVersion"] != "1.0.1" {
				t.Fatal(result)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if state == "updated" {
				if !bytes.Equal(data, f.binary) {
					t.Fatal("update result preceded replacement")
				}
			} else if string(data) != "old binary" {
				t.Fatal("check/unchanged/pending replaced target")
			}
		})
	}
}

func TestNativeAPIAliasAndNoBodyMutationContracts(t *testing.T) {
	r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
		if req.Method != "POST" {
			t.Fatal(req.Method)
		}
		if req.Body != nil {
			data, _ := io.ReadAll(req.Body)
			if len(data) != 0 {
				t.Fatal("unexpected body")
			}
		}
		return response(204, ""), nil
	})
	for _, args := range [][]string{{"api", "POST", "/action", "--json"}, {"api", "post", "--json", "/action"}} {
		r.Out.(*bytes.Buffer).Reset()
		if err := r.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if r.Out.(*bytes.Buffer).String() != "null\n" {
			t.Fatal("204 result")
		}
	}
	// Human mutations without a display response preserve the original contract.
	r = configuredRunner(t, func(*http.Request) (*http.Response, error) { return response(200, `{}`), nil })
	if done, err := r.mutation(context.Background(), Config{Server: "http://s2d.test"}, "POST", "/resource", nil, nil, false); err != nil || done {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"help"}, {"help", "--version"}, {"help", "-V"}} {
		if err := r.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
	}
}

func TestJSONErrorRetainsNonSuccessHTTPStatus(t *testing.T) {
	r := configuredRunner(t, func(*http.Request) (*http.Response, error) { return response(428, `{"detail":"precondition"}`), nil })
	var problem *APIError
	if err := r.Run(context.Background(), []string{"whoami", "--json"}); !errors.As(err, &problem) || problem.Status != 428 {
		t.Fatalf("status lost: %v", err)
	}
}

// checkOptionList requires help to list every flag the command parses as
// --name, followed by its kind, with each description indented the same way.
func checkOptionList(t *testing.T, key, help string) {
	t.Helper()
	_, options, _ := strings.Cut(help, "\nOptions:\n")
	options, _, _ = strings.Cut(options, "\n\n")
	lines := strings.Split(options, "\n")
	var listed []string
	for index := 0; index < len(lines); index += 2 {
		name, description := lines[index], ""
		if index+1 < len(lines) {
			description = lines[index+1]
		}
		if !strings.HasPrefix(description, optionIndent) || strings.TrimSpace(description) == "" {
			t.Fatalf("%s: option %q has no description indented by %q:\n%s", key, name, optionIndent, options)
		}
		if name == "  -h, --help" {
			continue
		}
		if !strings.HasPrefix(name, "  --") {
			t.Fatalf("%s lists %q without two dashes:\n%s", key, name, options)
		}
		listed = append(listed, strings.Fields(name)[0])
	}
	var parsed []string
	newCommandFlags(key).VisitAll(func(option *flag.Flag) { parsed = append(parsed, "--"+option.Name) })
	if strings.Join(listed, " ") != strings.Join(parsed, " ") {
		t.Fatalf("%s help lists %v, but parses %v", key, listed, parsed)
	}
}
