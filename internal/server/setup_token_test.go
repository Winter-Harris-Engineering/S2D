package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

// setupRaceBackend reports that setup is required, then fails when creating
// the administrator, as when a concurrent request completes setup first.
type setupRaceBackend struct {
	storeBackend
	err error
}

func (setupRaceBackend) SetupRequired(context.Context) (bool, error) { return true, nil }

func (b setupRaceBackend) BootstrapAdmin(context.Context, string, string, string) (core.User, error) {
	return core.User{}, b.err
}

func setupBody(token string) map[string]string {
	return map[string]string{"setupToken": token, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": "correct horse battery staple"}
}

func TestSetupRequiresTheConfiguredToken(t *testing.T) {
	app := testApp(t)
	for _, token := range []string{"", "wrong-setup-token-0123456789"} {
		status, response, cookie := perform(t, app, http.MethodPost, "/api/v1/setup", setupBody(token), "")
		if status != http.StatusForbidden || cookie != "" || !bytes.Contains(response, []byte("server log")) {
			t.Fatalf("setup with token %q = %d %s, cookie %q", token, status, response, cookie)
		}
	}
	status, _, _ := perform(t, app, http.MethodGet, "/api/v1/setup", nil, "")
	if status != http.StatusOK {
		t.Fatalf("setup status after rejected attempts = %d", status)
	}
	// Whitespace copied from a terminal around the token is ignored.
	status, response, cookie := perform(t, app, http.MethodPost, "/api/v1/setup", setupBody("  "+testSetupToken+"\n"), "")
	if status != http.StatusCreated || cookie == "" {
		t.Fatalf("setup with the token = %d %s", status, response)
	}
	status, response, _ = perform(t, app, http.MethodPost, "/api/v1/setup", setupBody(testSetupToken), "")
	if status != http.StatusConflict || !bytes.Contains(response, []byte("already been completed")) {
		t.Fatalf("repeated setup = %d %s", status, response)
	}
}

func TestSetupFailuresAfterTheTokenCheck(t *testing.T) {
	body, err := json.Marshal(setupBody(testSetupToken))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		err    error
		status int
	}{{core.ErrSetupCompleted, http.StatusConflict}, {errors.New("database failure"), http.StatusInternalServerError}} {
		server := &Server{store: setupRaceBackend{err: test.err}, logger: discardLogger(), setupTokenHash: appauth.HashToken(testSetupToken)}
		recorder := httptest.NewRecorder()
		server.bootstrap(recorder, directRequest(http.MethodPost, string(body), core.User{}, nil))
		if recorder.Code != test.status {
			t.Fatalf("bootstrap with %v = %d, want %d", test.err, recorder.Code, test.status)
		}
	}
	server := &Server{store: setupRaceBackend{}, logger: discardLogger(), setupTokenHash: appauth.HashToken(testSetupToken)}
	recorder := httptest.NewRecorder()
	server.bootstrap(recorder, directRequest(http.MethodPost, "{", core.User{}, nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("malformed setup body = %d", recorder.Code)
	}
}

func TestSetupIsRefusedWithoutAConfiguredToken(t *testing.T) {
	app := New(testSQLiteStore(t), Options{PublicURL: "http://simple.test", Logger: discardLogger()})
	for _, token := range []string{"", testSetupToken} {
		if status, response, _ := perform(t, app, http.MethodPost, "/api/v1/setup", setupBody(token), ""); status != http.StatusForbidden {
			t.Fatalf("unconfigured setup with token %q = %d %s", token, status, response)
		}
	}
}
