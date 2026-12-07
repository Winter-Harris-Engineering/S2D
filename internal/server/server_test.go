package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"s2d/internal/store/sqlite"
)

func TestBootstrapAuthenticationAdminAndProjects(t *testing.T) {
	app := testApp(t)
	status, health, _ := perform(t, app, http.MethodGet, "/api/v1/health", nil, "")
	if status != http.StatusOK || !bytes.Contains(health, []byte(`"service":"s2d"`)) || !bytes.Contains(health, []byte(`"apiVersion":"v1"`)) {
		t.Fatalf("health status = %d, body = %s", status, health)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/setup", nil, "")
	if status != http.StatusOK {
		t.Fatalf("setup status = %d", status)
	}
	status, response, adminCookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": "correct horse battery staple",
	}, "")
	if status != http.StatusCreated || adminCookie == "" {
		t.Fatalf("bootstrap status = %d, body = %s, cookie = %q", status, response, adminCookie)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Other Admin", "email": "other@example.com", "password": "correct horse battery staple",
	}, "")
	if status != http.StatusConflict {
		t.Fatalf("second bootstrap status = %d", status)
	}

	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"displayName": "Project User", "email": "user@example.com", "password": "another secure password", "role": "user",
	}, adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create user status = %d", status)
	}
	status, _, userCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email": "user@example.com", "password": "another secure password",
	}, "")
	if status != http.StatusOK || userCookie == "" {
		t.Fatalf("user login status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/admin/users", nil, userCookie)
	if status != http.StatusForbidden {
		t.Fatalf("non-admin admin-page status = %d", status)
	}
	status, response, _ = perform(t, app, http.MethodPost, "/api/v1/admin/organizations", map[string]any{
		"name": "Example Organization",
	}, adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create organization status = %d, body = %s", status, response)
	}
	var organizationResult struct {
		Organization struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"organization"`
	}
	if err := json.Unmarshal(response, &organizationResult); err != nil || organizationResult.Organization.ID == "" || organizationResult.Organization.Slug != "example-organization" {
		t.Fatalf("invalid organization response: %s (%v)", response, err)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/admin/organizations", map[string]any{
		"name": "Client Chosen Slug", "slug": "not-allowed",
	}, adminCookie)
	if status != http.StatusBadRequest {
		t.Fatalf("client-provided organization slug status = %d", status)
	}
	status, response, _ = perform(t, app, http.MethodPatch, "/api/v1/admin/organizations/"+organizationResult.Organization.ID, map[string]any{
		"name": "Example Workspace",
	}, adminCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte("Example Workspace")) || !bytes.Contains(response, []byte(`"slug":"example-workspace"`)) {
		t.Fatalf("update organization status = %d, body = %s", status, response)
	}
	status, _, _ = perform(t, app, http.MethodPatch, "/api/v1/admin/organizations/"+organizationResult.Organization.ID, map[string]any{
		"name": "Denied",
	}, userCookie)
	if status != http.StatusForbidden {
		t.Fatalf("non-admin update organization status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "Missing Organization",
	}, userCookie)
	if status != http.StatusBadRequest {
		t.Fatalf("organization-less project status = %d", status)
	}
	var createdUser struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/admin/users", nil, adminCookie)
	if status != http.StatusOK {
		t.Fatalf("list users status = %d", status)
	}
	var usersResult struct {
		Users []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"users"`
	}
	if err := json.Unmarshal(response, &usersResult); err != nil {
		t.Fatal(err)
	}
	for _, user := range usersResult.Users {
		if user.Email == "user@example.com" {
			createdUser.User.ID = user.ID
		}
	}
	status, response, _ = perform(t, app, http.MethodPut, "/api/v1/admin/organizations/"+organizationResult.Organization.ID+"/members/"+createdUser.User.ID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("add organization member status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/organizations", nil, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte("example-workspace")) {
		t.Fatalf("member organization list status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodPost, "/api/v1/projects", map[string]any{
		"organizationId": organizationResult.Organization.ID, "name": "Control Plane", "description": "Core service",
	}, userCookie)
	if status != http.StatusCreated {
		t.Fatalf("create project status = %d, body = %s", status, response)
	}
	var projectResult struct {
		Project struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"project"`
	}
	if err := json.Unmarshal(response, &projectResult); err != nil || projectResult.Project.ID == "" || projectResult.Project.Slug != "control-plane" {
		t.Fatalf("invalid project response: %s (%v)", response, err)
	}
	for _, endpoint := range []string{
		"/api/v1/organizations/" + organizationResult.Organization.ID,
		"/api/v1/organizations/" + organizationResult.Organization.ID + "/memberships",
		"/api/v1/organizations/" + organizationResult.Organization.ID + "/teams",
		"/api/v1/organizations/" + organizationResult.Organization.ID + "/projects",
	} {
		status, response, _ = perform(t, app, http.MethodGet, endpoint, nil, userCookie)
		if status != http.StatusOK {
			t.Fatalf("organization workspace endpoint %s status = %d, body = %s", endpoint, status, response)
		}
	}
	status, response, _ = perform(t, app, http.MethodPatch, "/api/v1/projects/"+projectResult.Project.ID, map[string]any{
		"name": "Control Plane Updated", "description": "Updated service",
	}, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte("Control Plane Updated")) || !bytes.Contains(response, []byte(`"slug":"control-plane-updated"`)) {
		t.Fatalf("update project status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectResult.Project.ID+"/work-items", map[string]any{
		"title": "Ship planner", "description": "Board and list views", "assigneeId": createdUser.User.ID,
	}, userCookie)
	if status != http.StatusCreated || !bytes.Contains(response, []byte(`"number":1`)) || !bytes.Contains(response, []byte(`"status":"backlog"`)) || !bytes.Contains(response, []byte(`"priority":"medium"`)) {
		t.Fatalf("create work item status = %d, body = %s", status, response)
	}
	var workItemResult struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	if err := json.Unmarshal(response, &workItemResult); err != nil || workItemResult.Item.ID == "" {
		t.Fatalf("invalid work item response: %s (%v)", response, err)
	}
	status, response, _ = perform(t, app, http.MethodPatch, "/api/v1/projects/"+projectResult.Project.ID+"/work-items/"+workItemResult.Item.ID, map[string]any{
		"title": "Ship project planner", "description": "Accessible board and list views", "status": "in_progress", "priority": "urgent", "assigneeId": "",
	}, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte(`"status":"in_progress"`)) || !bytes.Contains(response, []byte(`"priority":"urgent"`)) {
		t.Fatalf("update work item status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectResult.Project.ID+"/work-items", nil, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte("Ship project planner")) {
		t.Fatalf("list work items status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectResult.Project.ID+"/work-items/"+workItemResult.Item.ID+"/activity", nil, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte(`"action":"created"`)) || !bytes.Contains(response, []byte(`"action":"updated"`)) || !bytes.Contains(response, []byte("Changed status")) {
		t.Fatalf("work item activity status = %d, body = %s", status, response)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectResult.Project.ID+"/work-items", map[string]any{
		"title": "Invalid status", "description": "", "status": "blocked", "priority": "medium", "assigneeId": "",
	}, userCookie)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid work item status = %d", status)
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectResult.Project.ID+"/members", nil, userCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte(`"role":"owner"`)) {
		t.Fatalf("project members status = %d, body = %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodGet, "/api/v1/projects", nil, adminCookie)
	if status != http.StatusOK || !bytes.Contains(response, []byte("Control Plane")) {
		t.Fatalf("admin project list status = %d, body = %s", status, response)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/logout", nil, userCookie)
	if status != http.StatusNoContent {
		t.Fatalf("logout status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/me", nil, userCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("logged-out session status = %d", status)
	}
}

func TestDeviceAuthorizationIsOneTime(t *testing.T) {
	app := testApp(t)
	_, _, cookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": "correct horse battery staple",
	}, "")
	status, body, _ := perform(t, app, http.MethodPost, "/api/v1/auth/device/start", map[string]string{"clientName": "Test CLI"}, "")
	if status != http.StatusCreated {
		t.Fatalf("start status = %d", status)
	}
	var started struct {
		DeviceCode string `json:"deviceCode"`
		UserCode   string `json:"userCode"`
	}
	if err := json.Unmarshal(body, &started); err != nil {
		t.Fatal(err)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/device/token", map[string]string{"deviceCode": started.DeviceCode}, "")
	if status != http.StatusPreconditionRequired {
		t.Fatalf("pending token status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{"userCode": started.UserCode}, cookie)
	if status != http.StatusNoContent {
		t.Fatalf("approval status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/auth/device/token", map[string]string{"deviceCode": started.DeviceCode}, "")
	if status != http.StatusOK || !bytes.Contains(body, []byte("accessToken")) {
		t.Fatalf("token status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/device/token", map[string]string{"deviceCode": started.DeviceCode}, "")
	if status != http.StatusConflict {
		t.Fatalf("reused token status = %d", status)
	}
}

func TestProjectTeamAccessAPI(t *testing.T) {
	app := testApp(t)
	_, _, adminCookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Administrator", "email": "admin@example.com", "password": "correct horse battery staple",
	}, "")
	status, body, _ := perform(t, app, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"displayName": "Team Editor", "email": "editor@example.com", "password": "another secure password", "role": "user",
	}, adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create team editor status = %d, body = %s", status, body)
	}
	var userResult struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &userResult); err != nil {
		t.Fatal(err)
	}
	_, _, editorCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "editor@example.com", "password": "another secure password",
	}, "")
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/organizations", map[string]string{"name": "Engineering"}, adminCookie)
	var organizationResult struct {
		Organization struct {
			ID string `json:"id"`
		} `json:"organization"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &organizationResult) != nil {
		t.Fatalf("create organization status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodPut, "/api/v1/admin/organizations/"+organizationResult.Organization.ID+"/members/"+userResult.User.ID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("add direct organization member status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/teams", map[string]string{"organizationId": organizationResult.Organization.ID, "name": "Platform"}, adminCookie)
	var teamResult struct {
		Team struct {
			ID string `json:"id"`
		} `json:"team"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &teamResult) != nil {
		t.Fatalf("create team status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodPut, "/api/v1/admin/teams/"+teamResult.Team.ID+"/members/"+userResult.User.ID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("add team member status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": organizationResult.Organization.ID, "name": "Control Plane"}, adminCookie)
	var projectResult struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &projectResult) != nil {
		t.Fatalf("create project status = %d, body = %s", status, body)
	}
	base := "/api/v1/projects/" + projectResult.Project.ID
	status, body, _ = perform(t, app, http.MethodGet, base+"/direct-members", nil, adminCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"role":"owner"`)) {
		t.Fatalf("direct members status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodPut, base+"/teams/"+teamResult.Team.ID, map[string]string{"role": "viewer"}, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("set viewer team status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodGet, base+"/teams", nil, editorCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"name":"Platform"`)) || !bytes.Contains(body, []byte(`"role":"viewer"`)) {
		t.Fatalf("list project teams status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, base, nil, editorCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"currentRole":"viewer"`)) {
		t.Fatalf("team viewer project status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodPost, base+"/work-items", map[string]string{"title": "Denied", "status": "backlog", "priority": "medium"}, editorCookie)
	if status != http.StatusForbidden {
		t.Fatalf("team viewer mutation status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPut, base+"/teams/"+teamResult.Team.ID, map[string]string{"role": "editor"}, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("set editor team status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodPost, base+"/work-items", map[string]string{"title": "Team work", "status": "ready", "priority": "high", "assigneeId": userResult.User.ID}, editorCookie)
	if status != http.StatusCreated || !bytes.Contains(body, []byte(userResult.User.ID)) {
		t.Fatalf("team editor work item status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, base+"/members", nil, editorCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"email":"editor@example.com"`)) || !bytes.Contains(body, []byte(`"role":"editor"`)) {
		t.Fatalf("effective members status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodDelete, base+"/teams/"+teamResult.Team.ID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("remove team access status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, base, nil, editorCookie)
	if status != http.StatusNotFound {
		t.Fatalf("revoked team project status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodGet, base+"/work-items", nil, adminCookie)
	if status != http.StatusOK || bytes.Contains(body, []byte(`"assigneeId"`)) {
		t.Fatalf("revoked team assignment status = %d, body = %s", status, body)
	}
}

func TestAccountProfilePasswordAndSessions(t *testing.T) {
	app := testApp(t)
	const oldPassword = "correct horse battery staple"
	const newPassword = "a newly rotated secure password"
	_, _, currentCookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": oldPassword,
	}, "")
	status, _, otherCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": oldPassword}, "")
	if status != http.StatusOK || otherCookie == "" {
		t.Fatalf("second login status = %d", status)
	}

	status, body, _ := perform(t, app, http.MethodGet, "/api/v1/account/sessions", nil, currentCookie)
	var sessionResult struct {
		Sessions []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"sessions"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &sessionResult) != nil || len(sessionResult.Sessions) != 2 {
		t.Fatalf("sessions status = %d, body = %s", status, body)
	}
	var currentSessionID, otherSessionID string
	for _, session := range sessionResult.Sessions {
		if session.Current {
			currentSessionID = session.ID
		} else {
			otherSessionID = session.ID
		}
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/account/sessions/"+currentSessionID, nil, currentCookie)
	if status != http.StatusConflict {
		t.Fatalf("current-session revoke status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/account/sessions/"+otherSessionID, nil, currentCookie)
	if status != http.StatusNoContent {
		t.Fatalf("other-session revoke status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/me", nil, otherCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked session status = %d", status)
	}

	status, body, _ = perform(t, app, http.MethodPatch, "/api/v1/account/profile", map[string]string{"displayName": "Updated Administrator", "email": "updated@example.com"}, currentCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"displayName":"Updated Administrator"`)) {
		t.Fatalf("profile status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/account/password", map[string]string{"currentPassword": "incorrect password", "newPassword": newPassword}, currentCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("incorrect-current-password status = %d", status)
	}
	_, _, otherCookie = perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "updated@example.com", "password": oldPassword}, "")
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/account/password", map[string]string{"currentPassword": oldPassword, "newPassword": newPassword}, currentCookie)
	if status != http.StatusNoContent {
		t.Fatalf("password update status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/me", nil, otherCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("password update did not revoke other session, status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "updated@example.com", "password": oldPassword}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("old password login status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "updated@example.com", "password": newPassword}, "")
	if status != http.StatusOK {
		t.Fatalf("new password login status = %d", status)
	}
}

func TestValidationOriginAndUnknownRoutes(t *testing.T) {
	app := testApp(t)
	status, _, _ := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]string{"setupToken": testSetupToken, "displayName": "A", "email": "bad", "password": "short"}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("validation status = %d", status)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewReader([]byte(`{}`)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d", recorder.Code)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/missing", nil, "")
	if status != http.StatusNotFound {
		t.Fatalf("unknown API status = %d", status)
	}
}

func TestOriginMatchingRequestHostIsAllowed(t *testing.T) {
	app := testApp(t)
	body, err := json.Marshal(map[string]string{
		"setupToken": testSetupToken, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": "correct horse battery staple",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://192.0.2.10:8080/api/v1/setup", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://192.0.2.10:8080")
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("same-host origin status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}

func testApp(t *testing.T) http.Handler {
	t.Helper()
	store, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return New(store, Options{PublicURL: "http://simple.test", SetupToken: testSetupToken, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func perform(t *testing.T, app http.Handler, method, path string, body any, cookie string) (int, []byte, string) {
	t.Helper()
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(encoded))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, request)
	response := recorder.Result()
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	setCookie := ""
	if value := response.Header.Get("Set-Cookie"); value != "" {
		setCookie = value[:bytes.IndexByte([]byte(value), ';')]
	}
	return response.StatusCode, data, setCookie
}
