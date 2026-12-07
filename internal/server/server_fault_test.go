package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
	"s2d/internal/store/sqlite"
)

type bootstrapSessionFailureBackend struct{ storeBackend }

func (bootstrapSessionFailureBackend) SetupRequired(context.Context) (bool, error) {
	return true, nil
}

func (bootstrapSessionFailureBackend) BootstrapAdmin(context.Context, string, string, string) (core.User, error) {
	return core.User{ID: "admin", Role: core.RoleAdmin}, nil
}

func (bootstrapSessionFailureBackend) CreateSession(context.Context, string, string, string, time.Time) error {
	return errors.New("session failure")
}

type loginSessionFailureBackend struct {
	storeBackend
	passwordHash string
}

func (backend loginSessionFailureBackend) UserByEmail(context.Context, string) (sqlite.AuthUser, error) {
	return sqlite.AuthUser{User: core.User{ID: "user"}, PasswordHash: backend.passwordHash}, nil
}

func (loginSessionFailureBackend) CreateSession(context.Context, string, string, string, time.Time) error {
	return errors.New("session failure")
}

type passwordFailureBackend struct {
	storeBackend
	passwordHash string
	updateError  error
}

func (backend passwordFailureBackend) AuthUserByID(context.Context, string) (sqlite.AuthUser, error) {
	return sqlite.AuthUser{User: core.User{ID: "user"}, PasswordHash: backend.passwordHash}, nil
}

func (backend passwordFailureBackend) UpdatePassword(context.Context, string, string, string) error {
	return backend.updateError
}

type deviceFailureBackend struct {
	storeBackend
	authorization sqlite.DeviceAuthorization
	consumeError  error
	approveError  error
	sessionError  error
}

func (backend deviceFailureBackend) ConsumeDeviceAuthorization(context.Context, string) (sqlite.DeviceAuthorization, error) {
	return backend.authorization, backend.consumeError
}

func (backend deviceFailureBackend) ApproveDeviceAuthorization(context.Context, string, string) error {
	return backend.approveError
}

func (backend deviceFailureBackend) CreateSession(context.Context, string, string, string, time.Time) error {
	return backend.sessionError
}

type authorizedErrorBackend struct{ storeBackend }

func (authorizedErrorBackend) ProjectForUser(context.Context, string, string, bool) (core.Project, error) {
	return core.Project{ID: "p", CurrentRole: core.ProjectOwner}, nil
}

func (authorizedErrorBackend) OrganizationForUser(context.Context, string, string, bool) (core.Organization, error) {
	return core.Organization{ID: "o"}, nil
}

func (authorizedErrorBackend) ListOrganizationMembers(context.Context, string) ([]core.User, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListOrganizationMemberships(context.Context, string) ([]core.OrganizationMembership, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListOrganizationTeams(context.Context, string) ([]core.Team, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListOrganizationProjects(context.Context, string, string, bool) ([]core.Project, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListDirectOrganizationMembers(context.Context, string) ([]core.User, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) UpdateProject(context.Context, string, string, string) error {
	return errors.New("database failure")
}

func (authorizedErrorBackend) ListWorkItemsDetailed(context.Context, string) ([]core.WorkItem, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) CreateWorkItemDetailed(context.Context, string, string, core.WorkItemChanges) (core.WorkItem, error) {
	return core.WorkItem{}, errors.New("database failure")
}

func (authorizedErrorBackend) UpdateWorkItemDetailed(context.Context, string, string, string, core.WorkItemChanges) (core.WorkItem, error) {
	return core.WorkItem{}, errors.New("database failure")
}

func (authorizedErrorBackend) ListWorkItems(context.Context, string) ([]core.WorkItem, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) CreateWorkItem(context.Context, string, string, string, string, core.WorkItemStatus, core.WorkItemPriority, string) (core.WorkItem, error) {
	return core.WorkItem{}, errors.New("database failure")
}

func (authorizedErrorBackend) UpdateWorkItem(context.Context, string, string, string, string, string, core.WorkItemStatus, core.WorkItemPriority, string) (core.WorkItem, error) {
	return core.WorkItem{}, errors.New("database failure")
}

func (authorizedErrorBackend) ListProjectMembers(context.Context, string) ([]core.ProjectMember, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListDirectProjectMembers(context.Context, string) ([]core.ProjectMember, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) ListProjectTeams(context.Context, string) ([]core.ProjectTeamAccess, error) {
	return nil, errors.New("database failure")
}

func (authorizedErrorBackend) SetProjectMember(context.Context, string, string, core.ProjectRole) error {
	return errors.New("database failure")
}

func (authorizedErrorBackend) SetProjectTeam(context.Context, string, string, core.ProjectRole) error {
	return errors.New("database failure")
}

type viewerBackend struct{ authorizedErrorBackend }

func (viewerBackend) ProjectForUser(context.Context, string, string, bool) (core.Project, error) {
	return core.Project{ID: "p", CurrentRole: core.ProjectViewer}, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestClosedStoreHandlerFailures(t *testing.T) {
	store := testSQLiteStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, publicURL: "http://simple.test", logger: discardLogger()}
	user := core.User{ID: "user", Role: core.RoleAdmin}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
		params  map[string]string
		cookie  bool
	}{
		{"setup", server.setupStatus, http.MethodGet, "", nil, false},
		{"bootstrap", server.bootstrap, http.MethodPost, `{"displayName":"Admin","email":"admin@example.com","password":"correct horse battery staple"}`, nil, false},
		{"logout", server.logout, http.MethodPost, "", nil, true},
		{"profile", server.updateAccountProfile, http.MethodPatch, `{"displayName":"Valid User","email":"valid@example.com"}`, nil, false},
		{"password", server.updateAccountPassword, http.MethodPost, `{"currentPassword":"correct horse battery staple","newPassword":"another secure password"}`, nil, false},
		{"sessions", server.listAccountSessions, http.MethodGet, "", nil, false},
		{"revoke session", server.revokeSession, http.MethodDelete, "", map[string]string{"sessionID": "other"}, false},
		{"revoke others", server.revokeOtherSessions, http.MethodDelete, "", nil, false},
		{"device start", server.startDeviceAuthorization, http.MethodPost, `{}`, nil, false},
		{"device approve", server.approveDeviceAuthorization, http.MethodPost, `{"userCode":"CODE"}`, nil, false},
		{"device token", server.deviceToken, http.MethodPost, `{"deviceCode":"code"}`, nil, false},
		{"list users", server.listUsers, http.MethodGet, "", nil, false},
		{"create user", server.createUser, http.MethodPost, `{"displayName":"Valid User","email":"valid@example.com","password":"another secure password","role":"user"}`, nil, false},
		{"update user", server.updateUser, http.MethodPatch, `{"role":"user"}`, map[string]string{"userID": "u"}, false},
		{"list organizations", server.listOrganizations, http.MethodGet, "", nil, false},
		{"update organization", server.updateOrganization, http.MethodPatch, `{"name":"Valid"}`, map[string]string{"organizationID": "o"}, false},
		{"list direct org users", server.listDirectOrganizationMembers, http.MethodGet, "", map[string]string{"organizationID": "o"}, false},
		{"list teams", server.listTeams, http.MethodGet, "", nil, false},
		{"team members", server.listTeamMembers, http.MethodGet, "", map[string]string{"teamID": "t"}, false},
		{"list projects", server.listProjects, http.MethodGet, "", nil, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := directRequest(test.method, test.body, user, test.params)
			if test.cookie {
				request.AddCookie(&http.Cookie{Name: sessionCookie, Value: "token"})
			}
			test.handler(recorder, request)
			if recorder.Code < 400 {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAuthorizedHandlerFailuresAndInvalidBodies(t *testing.T) {
	server := &Server{store: authorizedErrorBackend{}, logger: discardLogger()}
	user := core.User{ID: "user", Role: core.RoleAdmin}
	params := map[string]string{"organizationID": "o", "projectID": "p", "workItemID": "i", "userID": "u", "teamID": "t"}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
	}{
		{"organization members", server.listOrganizationMembers, http.MethodGet, ""},
		{"organization memberships", server.listOrganizationMemberships, http.MethodGet, ""},
		{"organization teams", server.listOrganizationTeams, http.MethodGet, ""},
		{"organization projects", server.listOrganizationProjects, http.MethodGet, ""},
		{"direct organization members", server.listDirectOrganizationMembers, http.MethodGet, ""},
		{"update project", server.updateProject, http.MethodPatch, `{"name":"Valid"}`},
		{"list work", server.listWorkItems, http.MethodGet, ""},
		{"create work", server.createWorkItem, http.MethodPost, `{"title":"Issue","status":"backlog","priority":"medium"}`},
		{"update work", server.updateWorkItem, http.MethodPatch, `{"title":"Issue","status":"backlog","priority":"medium"}`},
		{"project members", server.listProjectMembers, http.MethodGet, ""},
		{"direct project members", server.listDirectProjectMembers, http.MethodGet, ""},
		{"project teams", server.listProjectTeams, http.MethodGet, ""},
		{"set member", server.setProjectMember, http.MethodPut, `{"role":"viewer"}`},
		{"set team", server.setProjectTeam, http.MethodPut, `{"role":"viewer"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			test.handler(recorder, directRequest(test.method, test.body, user, params))
			if recorder.Code < 400 {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}

	for _, test := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"profile", server.updateAccountProfile}, {"password", server.updateAccountPassword},
		{"device start", server.startDeviceAuthorization}, {"device approve", server.approveDeviceAuthorization},
		{"device token", server.deviceToken}, {"create user", server.createUser}, {"update user", server.updateUser},
		{"update organization", server.updateOrganization}, {"create team", server.createTeam},
		{"update project", server.updateProject}, {"create work", server.createWorkItem},
		{"update work", server.updateWorkItem}, {"set member", server.setProjectMember}, {"set team", server.setProjectTeam},
	} {
		t.Run("invalid "+test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			test.handler(recorder, directRequest(http.MethodPost, `{`, user, params))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status=%d", recorder.Code)
			}
		})
	}
	recorder := httptest.NewRecorder()
	server.updateAccountPassword(recorder, directRequest(http.MethodPost, `{"currentPassword":"anything","newPassword":"short"}`, user, params))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("short password status=%d", recorder.Code)
	}
}

func TestCryptographicAndSessionFailurePaths(t *testing.T) {
	logger := discardLogger()
	user := core.User{ID: "user", Role: core.RoleAdmin}
	originalHash, originalToken, originalCode := hashPassword, newToken, newUserCode
	t.Cleanup(func() { hashPassword, newToken, newUserCode = originalHash, originalToken, originalCode })

	setupTokenHash := appauth.HashToken(testSetupToken)
	setupBody := `{"setupToken":"` + testSetupToken + `","displayName":"Admin","email":"admin@example.com","password":"correct horse battery staple"}`
	hashPassword = func(string) (string, error) { return "", errors.New("hash failure") }
	recorder := httptest.NewRecorder()
	(&Server{store: bootstrapSessionFailureBackend{}, logger: logger, setupTokenHash: setupTokenHash}).bootstrap(recorder, directRequest(http.MethodPost, setupBody, user, nil))
	if recorder.Code != 400 {
		t.Fatalf("bootstrap hash status=%d", recorder.Code)
	}
	hashPassword = originalHash

	server := &Server{store: bootstrapSessionFailureBackend{}, logger: logger, setupTokenHash: setupTokenHash}
	recorder = httptest.NewRecorder()
	server.bootstrap(recorder, directRequest(http.MethodPost, setupBody, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("bootstrap session status=%d", recorder.Code)
	}

	passwordHash, err := appauth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	server = &Server{store: loginSessionFailureBackend{passwordHash: passwordHash}, logger: logger}
	recorder = httptest.NewRecorder()
	server.login(recorder, directRequest(http.MethodPost, `{"email":"user@example.com","password":"correct horse battery staple"}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("login session status=%d", recorder.Code)
	}

	server = &Server{store: passwordFailureBackend{passwordHash: passwordHash, updateError: errors.New("update failure")}, logger: logger}
	recorder = httptest.NewRecorder()
	server.updateAccountPassword(recorder, directRequest(http.MethodPost, `{"currentPassword":"correct horse battery staple","newPassword":"another secure password"}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("password update status=%d", recorder.Code)
	}
	hashPassword = func(string) (string, error) { return "", errors.New("hash failure") }
	recorder = httptest.NewRecorder()
	server.updateAccountPassword(recorder, directRequest(http.MethodPost, `{"currentPassword":"correct horse battery staple","newPassword":"another secure password"}`, user, nil))
	if recorder.Code != 400 {
		t.Fatalf("password hash status=%d", recorder.Code)
	}
	hashPassword = originalHash

	newToken = func(int) (string, string, error) { return "", "", errors.New("entropy failure") }
	if err := (&Server{store: bootstrapSessionFailureBackend{}, logger: logger}).issueBrowserSession(httptest.NewRecorder(), directRequest(http.MethodGet, "/", user, nil), user); err == nil {
		t.Fatal("token entropy error ignored")
	}
	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{}, logger: logger}).startDeviceAuthorization(recorder, directRequest(http.MethodPost, `{}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("device token entropy status=%d", recorder.Code)
	}
	newToken = originalToken
	newUserCode = func() (string, error) { return "", errors.New("entropy failure") }
	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{}, logger: logger}).startDeviceAuthorization(recorder, directRequest(http.MethodPost, `{}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("user code entropy status=%d", recorder.Code)
	}
	newUserCode = originalCode

	granted := sqlite.DeviceAuthorization{Approved: true, Granted: true, UserID: "user", ExpiresAt: time.Now().Add(time.Hour)}
	newToken = func(int) (string, string, error) { return "", "", errors.New("entropy failure") }
	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{authorization: granted}, logger: logger}).deviceToken(recorder, directRequest(http.MethodPost, `{"deviceCode":"code"}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("device issue entropy status=%d", recorder.Code)
	}
	newToken = originalToken
	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{authorization: granted, sessionError: errors.New("session failure")}, logger: logger}).deviceToken(recorder, directRequest(http.MethodPost, `{"deviceCode":"code"}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("device session status=%d", recorder.Code)
	}
	expired := sqlite.DeviceAuthorization{Approved: true, Consumed: true, ExpiresAt: time.Now().Add(-time.Hour)}
	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{authorization: expired}, logger: logger}).deviceToken(recorder, directRequest(http.MethodPost, `{"deviceCode":"code"}`, user, nil))
	if recorder.Code != http.StatusGone {
		t.Fatalf("expired device status=%d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	(&Server{store: deviceFailureBackend{approveError: errors.New("database failure")}, logger: logger}).approveDeviceAuthorization(recorder, directRequest(http.MethodPost, `{"userCode":"CODE"}`, user, nil))
	if recorder.Code != 500 {
		t.Fatalf("device approval status=%d", recorder.Code)
	}
}

func TestAuthorizationFailureBranches(t *testing.T) {
	logger := discardLogger()
	store := testSQLiteStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	server := &Server{store: store, logger: logger}
	user := core.User{ID: "user", Role: core.RoleUser}
	recorder := httptest.NewRecorder()
	if _, ok := server.authorizedProject(recorder, directRequest(http.MethodGet, "/", user, map[string]string{"projectID": "p"}), false); ok || recorder.Code != 500 {
		t.Fatalf("project database auth=%d", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	if _, ok := server.authorizedOrganization(recorder, directRequest(http.MethodGet, "/", user, map[string]string{"organizationID": "o"})); ok || recorder.Code != 500 {
		t.Fatalf("organization database auth=%d", recorder.Code)
	}

	server = &Server{store: viewerBackend{}, logger: logger}
	recorder = httptest.NewRecorder()
	if _, ok := server.authorizedProject(recorder, directRequest(http.MethodGet, "/", user, map[string]string{"projectID": "p"}), true); ok || recorder.Code != http.StatusForbidden {
		t.Fatalf("viewer owner check=%d", recorder.Code)
	}

	app := New(testSQLiteStore(t), Options{Logger: logger})
	status, _, _ := perform(t, app, http.MethodGet, "/api/v1/me", nil, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("missing auth status=%d", status)
	}
}
