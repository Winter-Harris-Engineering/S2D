package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func runScopeJSON(t *testing.T, r *Runner, args ...string) projectScope {
	t.Helper()
	r.Out.(*bytes.Buffer).Reset()
	if err := r.Run(context.Background(), append(args, "--json")); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	var scope projectScope
	if err := json.Unmarshal(r.Out.(*bytes.Buffer).Bytes(), &scope); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Out.(*bytes.Buffer).String(), "token") || r.Err.(*bytes.Buffer).Len() != 0 {
		t.Fatal("scope output exposed credentials or mixed output")
	}
	return scope
}

func TestOptionalProjectScopeLifecycle(t *testing.T) {
	projectName, slug := "Delivery Team", "delivery-team"
	available := true
	var paths []string
	r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		switch req.URL.Path {
		case "/api/v1/projects":
			if req.URL.Query().Get("cursor") == "" {
				return response(200, `{"projects":[{"id":"q","slug":"p","name":"Other","organizationId":"o"}],"page":{"nextCursor":"next"}}`), nil
			}
			if !available {
				return response(200, `{"projects":[]}`), nil
			}
			body, _ := json.Marshal(map[string]any{"projects": []projectSummary{{ID: "p", OrganizationID: "o", Name: projectName, Slug: slug, CurrentRole: "editor"}}})
			return response(200, string(body)), nil
		case "/api/v1/organizations":
			if req.URL.Query().Get("cursor") == "" {
				return response(200, `{"organizations":[{"id":"unrelated"}],"page":{"nextCursor":"more"}}`), nil
			}
			return response(200, `{"organizations":[{"id":"o","name":"Engineering","slug":"engineering"}]}`), nil
		case "/api/v1/projects/p/labels", "/api/v1/projects/q/labels":
			return response(200, `{"labels":[]}`), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	})
	if scope := runScopeJSON(t, r, "projects", "current"); scope.Project != nil || scope.Server != "http://s2d.test" || len(paths) != 0 {
		t.Fatal(scope, paths)
	}
	for _, selector := range []string{"delivery team", "delivery-team", "p"} {
		scope := runScopeJSON(t, r, "projects", "use", selector)
		if scope.Project.ID != "p" || scope.Organization.Name != "Engineering" {
			t.Fatal(scope)
		}
	}
	config, _ := r.loadConfig()
	if config.Token != "token" || !reflect.DeepEqual(config.ActiveProject, &projectSelection{Server: config.Server, ID: "p"}) {
		t.Fatal("selection did not preserve login or stable identity")
	}
	before, _ := os.ReadFile(r.ConfigPath)
	projectName, slug = "Renamed Team", "renamed-team"
	if scope := runScopeJSON(t, r, "projects", "current"); scope.Project.Name != projectName || scope.Project.ID != "p" {
		t.Fatal("current did not refresh name by ID")
	}
	for _, args := range [][]string{{"labels", "list"}, {"labels", "list", "--project", "Other"}} {
		paths = nil
		if err := r.Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		want := "/api/v1/projects/p/labels"
		if len(args) > 2 {
			want = "/api/v1/projects/q/labels"
		}
		if paths[len(paths)-1] != want {
			t.Fatal(paths)
		}
	}
	after, _ := os.ReadFile(r.ConfigPath)
	if !bytes.Equal(before, after) {
		t.Fatal("read or explicit override changed selection")
	}
	available = false
	for _, args := range [][]string{{"projects", "current", "--json"}, {"labels", "list", "--json"}} {
		err := r.Run(context.Background(), args)
		if err == nil || !strings.Contains(err.Error(), "no longer available") {
			t.Fatal("stale ID fell back to a colliding slug", err)
		}
	}
	// An explicit override remains usable when the saved project is unavailable.
	if err := r.Run(context.Background(), []string{"labels", "list", "--project", "q"}); err != nil {
		t.Fatal(err)
	}
	paths = nil
	for i := 0; i < 2; i++ {
		if scope := runScopeJSON(t, r, "projects", "clear"); scope.Project != nil || len(paths) != 0 {
			t.Fatal(scope, paths)
		}
	}
	config, _ = r.loadConfig()
	if config.ActiveProject != nil || config.Token != "token" || config.Server != "http://s2d.test" {
		t.Fatal("clear changed other configuration")
	}
}

func TestProjectContextMissingInvalidAndOffline(t *testing.T) {
	r := testRunner(t, func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network"); return nil, nil })
	for _, command := range []string{"current", "clear"} {
		if scope := runScopeJSON(t, r, "projects", command); scope.Server != "" || scope.Project != nil || scope.Organization != nil {
			t.Fatal(scope)
		}
		if _, err := os.Stat(r.ConfigPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unset inspection created config")
		}
		if err := r.Run(context.Background(), []string{"projects", command}); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"projects", "use"}, {"projects", "use", " "}, {"projects", "use", "p", "extra"}, {"projects", "current", "p"}, {"projects", "clear", "--unknown"}, {"projects", "use", "p"}} {
		if err := r.Run(context.Background(), append(args, "--json")); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if err := os.WriteFile(r.ConfigPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(context.Background(), []string{"projects", "clear"}); err == nil {
		t.Fatal("ignored malformed config")
	}
	for _, selection := range []*projectSelection{nil, {Server: "http://other.test", ID: "p"}, {Server: "http://s2d.test"}} {
		config := Config{Server: "http://s2d.test", Token: "token", ActiveProject: selection}
		if err := r.saveConfig(config); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"issues", "list"}, {"labels", "list"}, {"milestones", "list"}} {
			var structured *APIError
			err := r.Run(context.Background(), append(args, "--json"))
			if !errors.As(err, &structured) || !strings.Contains(err.Error(), "s2d projects use") {
				t.Fatalf("missing scope guidance: %v", err)
			}
		}
		if err := r.Run(context.Background(), []string{"issues", "list", "--project", "  "}); err == nil || !strings.Contains(err.Error(), "must not be empty") {
			t.Fatal("empty explicit project fell back", err)
		}
		if err := r.Run(context.Background(), []string{"issues", "list", "extra"}); err == nil {
			t.Fatal("list accepted extra positional argument")
		}
		// Clear also works without a valid login or matching server binding.
		config.Token = ""
		if err := r.saveConfig(config); err != nil {
			t.Fatal(err)
		}
		runScopeJSON(t, r, "projects", "clear")
	}
}

func TestProjectSelectionFailurePreservesConfig(t *testing.T) {
	for _, scenario := range []string{"ambiguous", "missing", "project HTTP error", "organization HTTP error", "missing organization", "save error"} {
		t.Run(scenario, func(t *testing.T) {
			r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/api/v1/projects" {
					switch scenario {
					case "ambiguous":
						return response(200, `{"projects":[{"id":"p","name":"Same"},{"id":"q","name":"same"}]}`), nil
					case "missing":
						return response(200, `{"projects":[]}`), nil
					case "project HTTP error":
						return response(403, `{"detail":"denied"}`), nil
					}
					return response(200, `{"projects":[{"id":"p","name":"Same","organizationId":"o"}]}`), nil
				}
				if scenario == "organization HTTP error" {
					return response(403, `{"detail":"denied"}`), nil
				}
				if scenario == "missing organization" {
					return response(200, `{"organizations":[]}`), nil
				}
				return response(200, `{"organizations":[{"id":"o","name":"Org"}]}`), nil
			})
			config, _ := r.loadConfig()
			config.ActiveProject = &projectSelection{Server: config.Server, ID: "old"}
			if err := r.saveConfig(config); err != nil {
				t.Fatal(err)
			}
			if scenario == "save error" {
				if os.Geteuid() == 0 {
					t.Skip("read-only config failure requires an ordinary user")
				}
				if err := os.Chmod(r.ConfigPath, 0o400); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(r.ConfigPath)
			err := r.Run(context.Background(), []string{"projects", "use", "Same", "--json"})
			if err == nil || r.Out.(*bytes.Buffer).Len() != 0 {
				t.Fatal("failed selection reported success")
			}
			if scenario == "save error" {
				if err := r.Run(context.Background(), []string{"projects", "clear", "--json"}); err == nil {
					t.Fatal("failed clear reported success")
				}
			}
			after, _ := os.ReadFile(r.ConfigPath)
			if !bytes.Equal(before, after) {
				t.Fatal("failed selection changed config")
			}
		})
	}
}

func TestScopeSurvivesLoginButServerSelectionClearsIt(t *testing.T) {
	r := configuredRunner(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/api/v1/auth/device/start":
			return response(200, `{"expiresIn":60,"interval":1}`), nil
		case "/api/v1/auth/device/token":
			return response(200, `{"accessToken":"new-token"}`), nil
		case "/api/v1/health":
			return response(200, `{"status":"ok","service":"s2d","apiVersion":"v1"}`), nil
		}
		return response(401, `{"detail":"expired"}`), nil
	})
	config, _ := r.loadConfig()
	config.ActiveProject = &projectSelection{Server: config.Server, ID: "p"}
	if err := r.saveConfig(config); err != nil {
		t.Fatal(err)
	}
	r.Sleep = func(context.Context, time.Duration) error { return nil }
	if err := r.Run(context.Background(), []string{"login", "--no-browser"}); err != nil {
		t.Fatal(err)
	}
	config, _ = r.loadConfig()
	if config.ActiveProject == nil || config.Token != "new-token" {
		t.Fatal("login lost selection")
	}
	var remote *APIError
	err := r.Run(context.Background(), []string{"projects", "current", "--json"})
	if !errors.As(err, &remote) || remote.Status != 401 {
		t.Fatal("active scope hid authentication error", err)
	}
	if err := r.Run(context.Background(), []string{"server", "http://s2d.test"}); err != nil {
		t.Fatal(err)
	}
	config, _ = r.loadConfig()
	if config.ActiveProject != nil || config.Token != "" {
		t.Fatal("server reselection retained scope/login")
	}
	// Both human scope forms surface broken output streams.
	r.Out = failedOutput{}
	for _, scope := range []projectScope{{}, {Server: "s", Project: &projectSummary{ID: "p"}, Organization: &organizationSummary{ID: "o"}}} {
		if err := r.printProjectScope(scope, false); err == nil {
			t.Fatal("output error ignored")
		}
	}
}
