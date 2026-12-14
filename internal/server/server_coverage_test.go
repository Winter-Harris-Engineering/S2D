package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"s2d/internal/core"
	"s2d/internal/store/sqlite"
)

type apiFixture struct {
	app          http.Handler
	adminCookie  string
	userCookie   string
	adminID      string
	userID       string
	secondUserID string
	orgID        string
	teamID       string
	projectID    string
}

func newAPIFixture(t *testing.T) apiFixture {
	t.Helper()
	app := testApp(t)
	status, body, adminCookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]string{
		"setupToken": testSetupToken, "displayName": "Administrator", "email": "admin@example.com", "password": "correct horse battery staple",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("bootstrap=%d %s", status, body)
	}
	var bootstrap struct {
		User core.User `json:"user"`
	}
	if err := json.Unmarshal(body, &bootstrap); err != nil {
		t.Fatal(err)
	}
	createUser := func(name, email string) string {
		status, body, _ := perform(t, app, http.MethodPost, "/api/v1/admin/users", map[string]string{
			"displayName": name, "email": email, "password": "another secure password", "role": "user",
		}, adminCookie)
		if status != http.StatusCreated {
			t.Fatalf("create user=%d %s", status, body)
		}
		var result struct {
			User core.User `json:"user"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		return result.User.ID
	}
	userID := createUser("Project User", "user@example.com")
	secondUserID := createUser("Second User", "second@example.com")
	_, _, userCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "user@example.com", "password": "another secure password",
	}, "")
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/organizations", map[string]string{"name": "Engineering"}, adminCookie)
	var organization struct {
		Organization core.Organization `json:"organization"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &organization) != nil {
		t.Fatalf("create org=%d %s", status, body)
	}
	for _, id := range []string{userID, secondUserID} {
		status, body, _ = perform(t, app, http.MethodPut, "/api/v1/admin/organizations/"+organization.Organization.ID+"/members/"+id, nil, adminCookie)
		if status != http.StatusNoContent {
			t.Fatalf("add member=%d %s", status, body)
		}
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/teams", map[string]string{"organizationId": organization.Organization.ID, "name": "Platform"}, adminCookie)
	var team struct {
		Team core.Team `json:"team"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &team) != nil {
		t.Fatalf("create team=%d %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": organization.Organization.ID, "name": "Planner"}, adminCookie)
	var project struct {
		Project core.Project `json:"project"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &project) != nil {
		t.Fatalf("create project=%d %s", status, body)
	}
	return apiFixture{app: app, adminCookie: adminCookie, userCookie: userCookie, adminID: bootstrap.User.ID, userID: userID, secondUserID: secondUserID, orgID: organization.Organization.ID, teamID: team.Team.ID, projectID: project.Project.ID}
}

func TestManagementRouteCoverage(t *testing.T) {
	fixture := newAPIFixture(t)
	checks := []struct {
		method string
		path   string
		body   any
		status int
		cookie string
	}{
		{http.MethodGet, "/api/v1/me", nil, 200, fixture.adminCookie},
		{http.MethodDelete, "/api/v1/account/sessions", nil, 204, fixture.adminCookie},
		{http.MethodGet, "/api/v1/organizations/" + fixture.orgID + "/members", nil, 200, fixture.userCookie},
		{http.MethodGet, "/api/v1/admin/organizations/" + fixture.orgID + "/members", nil, 200, fixture.adminCookie},
		{http.MethodGet, "/api/v1/teams", nil, 200, fixture.adminCookie},
		{http.MethodPut, "/api/v1/admin/teams/" + fixture.teamID + "/members/" + fixture.userID, nil, 204, fixture.adminCookie},
		{http.MethodGet, "/api/v1/admin/teams/" + fixture.teamID + "/members", nil, 200, fixture.adminCookie},
		{http.MethodGet, "/api/v1/teams", nil, 200, fixture.userCookie},
		{http.MethodPut, "/api/v1/projects/" + fixture.projectID + "/members/" + fixture.secondUserID, map[string]string{"role": "editor"}, 204, fixture.adminCookie},
		{http.MethodGet, "/api/v1/projects/" + fixture.projectID + "/direct-members", nil, 200, fixture.adminCookie},
		{http.MethodDelete, "/api/v1/projects/" + fixture.projectID + "/members/" + fixture.secondUserID, nil, 204, fixture.adminCookie},
		{http.MethodDelete, "/api/v1/admin/teams/" + fixture.teamID + "/members/" + fixture.userID, nil, 204, fixture.adminCookie},
		{http.MethodDelete, "/api/v1/admin/organizations/" + fixture.orgID + "/members/" + fixture.secondUserID, nil, 204, fixture.adminCookie},
		{http.MethodPatch, "/api/v1/admin/users/" + fixture.secondUserID, map[string]any{"role": "user", "disabled": true}, 200, fixture.adminCookie},
	}
	for _, check := range checks {
		status, body, _ := perform(t, fixture.app, check.method, check.path, check.body, check.cookie)
		if status != check.status {
			t.Errorf("%s %s=%d, want %d: %s", check.method, check.path, status, check.status, body)
		}
	}
}

func TestRouteValidationAndDomainErrors(t *testing.T) {
	fixture := newAPIFixture(t)
	longName := strings.Repeat("n", 101)
	longProjectDescription := strings.Repeat("d", 2001)
	longIssueDescription := strings.Repeat("d", 10001)
	longIssueTitle := strings.Repeat("t", 201)
	checks := []struct {
		method string
		path   string
		body   any
		cookie string
		status int
	}{
		{http.MethodPost, "/api/v1/auth/login", "invalid", "", 400},
		{http.MethodPost, "/api/v1/auth/device/start", map[string]string{"clientName": strings.Repeat("x", 101)}, "", 400},
		{http.MethodPost, "/api/v1/auth/device/start", map[string]string{}, "", 201},
		{http.MethodPost, "/api/v1/auth/device/approve", map[string]string{"userCode": "missing"}, fixture.adminCookie, 404},
		{http.MethodPost, "/api/v1/auth/device/token", map[string]string{"deviceCode": "missing"}, "", 400},
		{http.MethodPost, "/api/v1/admin/users", map[string]string{"displayName": "Valid User", "email": "valid@example.com", "password": "another secure password", "role": "invalid"}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/admin/users", map[string]string{"displayName": "Project User", "email": "user@example.com", "password": "another secure password", "role": "user"}, fixture.adminCookie, 409},
		{http.MethodPatch, "/api/v1/admin/users/" + fixture.userID, map[string]string{"role": "invalid"}, fixture.adminCookie, 400},
		{http.MethodPatch, "/api/v1/admin/users/missing", map[string]string{"role": "user"}, fixture.adminCookie, 404},
		{http.MethodPost, "/api/v1/admin/organizations", map[string]string{"name": "--"}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/admin/organizations", map[string]string{"name": "Engineering"}, fixture.adminCookie, 409},
		{http.MethodPatch, "/api/v1/admin/organizations/missing", map[string]string{"name": "Missing"}, fixture.adminCookie, 404},
		{http.MethodPost, "/api/v1/admin/teams", map[string]string{"name": "Team"}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/admin/teams", map[string]string{"organizationId": "missing", "name": "Team"}, fixture.adminCookie, 409},
		{http.MethodPut, "/api/v1/admin/organizations/missing/members/" + fixture.userID, nil, fixture.adminCookie, 409},
		{http.MethodDelete, "/api/v1/admin/organizations/" + fixture.orgID + "/members/missing", nil, fixture.adminCookie, 404},
		{http.MethodPut, "/api/v1/admin/teams/missing/members/" + fixture.userID, nil, fixture.adminCookie, 409},
		{http.MethodDelete, "/api/v1/admin/teams/" + fixture.teamID + "/members/missing", nil, fixture.adminCookie, 404},
		{http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": fixture.orgID, "name": longName}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": fixture.orgID, "name": "Long Project", "description": longProjectDescription}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": "missing", "name": "Missing Org"}, fixture.adminCookie, 404},
		{http.MethodPatch, "/api/v1/projects/" + fixture.projectID, map[string]string{"name": "Valid", "description": longProjectDescription}, fixture.adminCookie, 400},
		{http.MethodPut, "/api/v1/projects/" + fixture.projectID + "/members/" + fixture.userID, map[string]string{"role": "owner"}, fixture.adminCookie, 400},
		{http.MethodDelete, "/api/v1/projects/" + fixture.projectID + "/members/" + fixture.adminID, nil, fixture.adminCookie, 404},
		{http.MethodPut, "/api/v1/projects/" + fixture.projectID + "/teams/" + fixture.teamID, map[string]string{"role": "owner"}, fixture.adminCookie, 400},
		{http.MethodDelete, "/api/v1/projects/" + fixture.projectID + "/teams/" + fixture.teamID, nil, fixture.adminCookie, 404},
		{http.MethodPost, "/api/v1/projects/" + fixture.projectID + "/work-items", map[string]string{"title": longIssueTitle, "status": "backlog", "priority": "medium"}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/projects/" + fixture.projectID + "/work-items", map[string]string{"title": "Issue", "description": longIssueDescription, "status": "backlog", "priority": "medium"}, fixture.adminCookie, 400},
		{http.MethodPost, "/api/v1/projects/" + fixture.projectID + "/work-items", map[string]string{"title": "Issue", "status": "backlog", "priority": "invalid"}, fixture.adminCookie, 400},
		{http.MethodPatch, "/api/v1/projects/" + fixture.projectID + "/work-items/missing", map[string]string{"title": "Issue", "status": "backlog", "priority": "medium"}, fixture.adminCookie, 404},
		{http.MethodGet, "/api/v1/projects/" + fixture.projectID + "/work-items/missing/activity", nil, fixture.adminCookie, 404},
	}
	for _, check := range checks {
		status, body, _ := perform(t, fixture.app, check.method, check.path, check.body, check.cookie)
		if status != check.status {
			t.Errorf("%s %s=%d, want %d: %s", check.method, check.path, status, check.status, body)
		}
	}

	for _, path := range []string{
		"/api/v1/organizations/missing", "/api/v1/organizations/missing/members", "/api/v1/organizations/missing/memberships",
		"/api/v1/organizations/missing/teams", "/api/v1/organizations/missing/projects", "/api/v1/projects/missing",
		"/api/v1/projects/missing/work-items", "/api/v1/projects/missing/members", "/api/v1/projects/missing/direct-members", "/api/v1/projects/missing/teams",
	} {
		status, body, _ := perform(t, fixture.app, http.MethodGet, path, nil, fixture.adminCookie)
		if status != http.StatusNotFound {
			t.Errorf("GET %s=%d: %s", path, status, body)
		}
	}
	for _, request := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/projects/missing"},
		{http.MethodPost, "/api/v1/projects/missing/work-items"},
		{http.MethodPatch, "/api/v1/projects/missing/work-items/missing"},
		{http.MethodGet, "/api/v1/projects/missing/work-items/missing/activity"},
		{http.MethodPut, "/api/v1/projects/missing/members/u"},
		{http.MethodDelete, "/api/v1/projects/missing/members/u"},
		{http.MethodPut, "/api/v1/projects/missing/teams/t"},
		{http.MethodDelete, "/api/v1/projects/missing/teams/t"},
	} {
		status, _, _ := perform(t, fixture.app, request.method, request.path, map[string]string{"name": "Valid", "title": "Issue", "status": "backlog", "priority": "medium", "role": "viewer"}, fixture.adminCookie)
		if status != http.StatusNotFound {
			t.Errorf("%s %s=%d", request.method, request.path, status)
		}
	}
}

func TestHelpersOriginsAndWebServing(t *testing.T) {
	New(testSQLiteStore(t), Options{PublicURL: "http://simple.test"})
	server := &Server{publicURL: "https://public.test", logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	request := httptest.NewRequest(http.MethodGet, "http://request.test/path", nil)
	for origin, want := range map[string]bool{
		"https://public.test/":     true,
		"http://request.test":      true,
		"ftp://request.test":       false,
		"https://other.test":       false,
		"http://user@request.test": false,
	} {
		if got := server.originAllowed(request, origin); got != want {
			t.Errorf("originAllowed(%q)=%v want %v", origin, got, want)
		}
	}
	if bearerToken(httptest.NewRequest(http.MethodGet, "/", nil)) != "" {
		t.Fatal("missing bearer token found")
	}
	bearerRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	bearerRequest.Header.Set("Authorization", "bEaReR token")
	if bearerToken(bearerRequest) != "token" {
		t.Fatal("bearer token not parsed")
	}
	if !strings.Contains(server.String(), "https://public.test") {
		t.Fatal("server string missing URL")
	}

	for name, check := range map[string]func(http.ResponseWriter) bool{
		"identity profile": func(w http.ResponseWriter) bool {
			return validateIdentity(w, "x", "bad", "a sufficiently long password")
		},
		"identity password": func(w http.ResponseWriter) bool { return validateIdentity(w, "Valid", "valid@example.com", "short") },
		"profile email":     func(w http.ResponseWriter) bool { return validateProfile(w, "Valid", "bad") },
		"resource length":   func(w http.ResponseWriter) bool { return validateResourceName(w, "name", "x") },
		"resource slug":     func(w http.ResponseWriter) bool { return validateResourceName(w, "name", "--") },
		"work title": func(w http.ResponseWriter) bool {
			return validateWorkItem(w, workItemInput{Status: core.WorkItemBacklog, Priority: core.WorkItemMedium})
		},
		"work description": func(w http.ResponseWriter) bool {
			return validateWorkItem(w, workItemInput{Title: "x", Description: strings.Repeat("d", 10001), Status: core.WorkItemBacklog, Priority: core.WorkItemMedium})
		},
		"work status": func(w http.ResponseWriter) bool {
			return validateWorkItem(w, workItemInput{Title: "x", Status: "invalid", Priority: core.WorkItemMedium})
		},
		"work priority": func(w http.ResponseWriter) bool {
			return validateWorkItem(w, workItemInput{Title: "x", Status: core.WorkItemBacklog, Priority: "invalid"})
		},
	} {
		recorder := httptest.NewRecorder()
		if check(recorder) {
			t.Errorf("%s unexpectedly valid", name)
		}
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("%s status=%d", name, recorder.Code)
		}
	}
	validRecorder := httptest.NewRecorder()
	if !validateResourceName(validRecorder, "name", "Valid") || !validateWorkItem(validRecorder, workItemInput{Title: "x", Status: core.WorkItemDone, Priority: core.WorkItemHigh}) {
		t.Fatal("valid resources rejected")
	}

	for _, err := range []error{core.ErrNotFound, core.ErrConflict, core.ErrOwnerMembershipRequired, core.ErrForbidden, errors.New("bad input")} {
		recorder := httptest.NewRecorder()
		if !handleStoreError(recorder, err) || recorder.Code < 400 {
			t.Errorf("handleStoreError(%v)=%d", err, recorder.Code)
		}
	}
	if handleStoreError(httptest.NewRecorder(), nil) {
		t.Fatal("nil store error handled")
	}

	multiple := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{} {}`))
	if decodeJSON(httptest.NewRecorder(), multiple, &map[string]any{}) {
		t.Fatal("multiple JSON objects accepted")
	}

	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("INDEX"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "asset.txt"), []byte("ASSET"), 0o600); err != nil {
		t.Fatal(err)
	}
	webServer := &Server{webDir: webDir, logger: server.logger}
	webChecks := []struct {
		path   string
		status int
		body   string
	}{
		{"/asset.txt", 200, "ASSET"}, {"/client/route", 200, "INDEX"}, {"/../secret", 404, ""},
	}
	for _, check := range webChecks {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = check.path
		webServer.serveWeb(recorder, req)
		if recorder.Code != check.status || check.body != "" && !strings.Contains(recorder.Body.String(), check.body) {
			t.Errorf("serveWeb(%s)=%d %q", check.path, recorder.Code, recorder.Body.String())
		}
	}
	missingWeb := &Server{webDir: t.TempDir(), logger: server.logger}
	recorder := httptest.NewRecorder()
	missingWeb.serveWeb(recorder, httptest.NewRequest(http.MethodGet, "/route", nil))
	if recorder.Code != 404 {
		t.Fatalf("missing index=%d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	server.serveWeb(recorder, httptest.NewRequest(http.MethodGet, "/route", nil))
	if recorder.Code != 404 {
		t.Fatalf("empty web dir=%d", recorder.Code)
	}
}

func testSQLiteStore(t *testing.T) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func directRequest(method, body string, user core.User, params map[string]string) *http.Request {
	request := httptest.NewRequest(method, "/", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	contextValue := context.WithValue(request.Context(), userKey, user)
	contextValue = context.WithValue(contextValue, sessionHashKey, "session")
	routeContext := chi.NewRouteContext()
	for key, value := range params {
		routeContext.URLParams.Add(key, value)
	}
	contextValue = context.WithValue(contextValue, chi.RouteCtxKey, routeContext)
	return request.WithContext(contextValue)
}
