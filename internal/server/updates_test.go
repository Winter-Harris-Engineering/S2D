package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"s2d/internal/core"
	"s2d/internal/releases"
)

// releaseFixture serves a GitHub Enterprise Server release API with a public
// team/s2d, a private team/private, and an older team/current release. Each
// list also has a newer CLI release, which is never a server update.
func releaseFixture(t *testing.T) (string, *http.Client) {
	t.Helper()
	var fixture *httptest.Server
	fixture = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const cli = `{"tag_name":"cli-v100.0.0","assets":[{"name":"s2d-linux-amd64"}]}`
		const compose = `[{"name":"compose.yaml"}]`
		switch r.URL.Path {
		case "/api/v3/repos/team/s2d/releases":
			fmt.Fprintf(w, `[%s,{"tag_name":"v99.0.0","html_url":%q,"assets":%s}]`, cli, fixture.URL+"/team/s2d/releases/tag/v99.0.0", compose)
		case "/api/v3/repos/team/private/releases":
			if r.Header.Get("Authorization") != "Bearer release-token" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `[%s,{"tag_name":"v99.0.1","assets":%s}]`, cli, compose)
		case "/api/v3/repos/team/current/releases":
			fmt.Fprintf(w, `[%s,{"tag_name":"v0.0.1","html_url":"https://elsewhere.example/release","assets":%s}]`, cli, compose)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fixture.Close)
	client := releases.HTTPClient()
	client.Transport = fixture.Client().Transport
	return fixture.URL, client
}

func decodeStatus(t *testing.T, body []byte) updateStatus {
	t.Helper()
	var status updateStatus
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("update status %s: %v", body, err)
	}
	return status
}

func TestUpdateSettingsChecksAndTokens(t *testing.T) {
	origin, client := releaseFixture(t)
	app := testAppWithOptions(t, Options{PublicURL: "http://simple.test", SSOKeyPath: filepath.Join(t.TempDir(), "s2d.db.sso-key"), ReleaseHTTPClient: client})
	_, _, admin := perform(t, app, http.MethodPost, "/api/v1/setup", setupBody(testSetupToken), "")
	request := func(method, path string, body any, wantStatus int) updateStatus {
		t.Helper()
		status, response, _ := perform(t, app, method, "/api/v1/admin/updates"+path, body, admin)
		if status != wantStatus {
			t.Fatalf("%s %s = %d %s", method, path, status, response)
		}
		if status != http.StatusOK {
			return updateStatus{}
		}
		return decodeStatus(t, response)
	}

	status := request(http.MethodGet, "", nil, http.StatusOK)
	if status.Repository != core.DefaultReleaseRepository || status.DefaultRepository != core.DefaultReleaseRepository || !status.AutomaticChecks || status.TokenConfigured || status.LastChecked != nil || status.CurrentVersion != core.Version {
		t.Fatalf("default status = %+v", status)
	}
	request(http.MethodPut, "/settings", map[string]any{"repository": "http://insecure.example/team/s2d", "automaticChecks": true}, http.StatusBadRequest)
	request(http.MethodPut, "/settings", map[string]any{"unknown": true}, http.StatusBadRequest)

	status = request(http.MethodPut, "/settings", map[string]any{"repository": origin + "/team/s2d.git", "automaticChecks": false}, http.StatusOK)
	if status.Repository != origin+"/team/s2d" || status.AutomaticChecks {
		t.Fatalf("saved settings = %+v", status)
	}
	status = request(http.MethodPost, "/check", nil, http.StatusOK)
	if status.LatestVersion == nil || *status.LatestVersion != "99.0.0" || !status.UpdateAvailable || status.ReleaseURL == nil || status.LastChecked == nil || status.Error != nil {
		t.Fatalf("checked status = %+v", status)
	}

	// A result for a previous repository is not reported for the new one.
	status = request(http.MethodPut, "/settings", map[string]any{"repository": origin + "/team/private", "automaticChecks": true}, http.StatusOK)
	if status.LastChecked != nil || status.LatestVersion != nil {
		t.Fatalf("stale result after a repository change = %+v", status)
	}
	status = request(http.MethodPost, "/check", nil, http.StatusOK)
	if status.Error == nil || !strings.Contains(*status.Error, "save an access token") || status.LatestVersion != nil {
		t.Fatalf("private repository without a token = %+v", status)
	}
	request(http.MethodPut, "/token", map[string]string{"token": "has spaces"}, http.StatusBadRequest)
	request(http.MethodPut, "/token", map[string]any{"token": 7}, http.StatusBadRequest)
	if status = request(http.MethodPut, "/token", map[string]string{"token": " release-token "}, http.StatusOK); !status.TokenConfigured {
		t.Fatalf("token not saved: %+v", status)
	}
	status = request(http.MethodPost, "/check", nil, http.StatusOK)
	if status.LatestVersion == nil || *status.LatestVersion != "99.0.1" || status.ReleaseURL != nil {
		t.Fatalf("private repository with a token = %+v", status)
	}

	// The token stays with its host and is dropped when the host changes.
	if status = request(http.MethodPut, "/settings", map[string]any{"repository": origin + "/team/current", "automaticChecks": true}, http.StatusOK); !status.TokenConfigured {
		t.Fatalf("token dropped for the same host: %+v", status)
	}
	status = request(http.MethodPost, "/check", nil, http.StatusOK)
	if status.UpdateAvailable || status.ReleaseURL != nil {
		t.Fatalf("an older release was offered: %+v", status)
	}
	if status = request(http.MethodPut, "/settings", map[string]any{"repository": "https://other.example.com/team/s2d", "automaticChecks": true}, http.StatusOK); status.TokenConfigured {
		t.Fatalf("token kept for another host: %+v", status)
	}
	request(http.MethodPut, "/settings", map[string]any{"repository": origin + "/team/private", "automaticChecks": true}, http.StatusOK)
	request(http.MethodPut, "/token", map[string]string{"token": "release-token"}, http.StatusOK)
	if status = request(http.MethodDelete, "/token", nil, http.StatusOK); status.TokenConfigured {
		t.Fatalf("token not removed: %+v", status)
	}
	_, audit, _ := perform(t, app, http.MethodGet, "/api/v1/admin/audit?limit=100", nil, admin)
	for _, action := range []string{"updates.settings_updated", "updates.token_saved", "updates.token_removed"} {
		if !bytes.Contains(audit, []byte(action)) {
			t.Fatalf("audit log lacks %s", action)
		}
	}
}

// updateSettingsBackend fails update settings reads or writes on request.
type updateSettingsBackend struct {
	storeBackend
	settings core.UpdateSettings
	readErr  error
	saveErr  error
}

func (b updateSettingsBackend) UpdateSettings(context.Context) (core.UpdateSettings, error) {
	return b.settings, b.readErr
}

func (b updateSettingsBackend) SaveUpdateSettings(context.Context, core.UpdateSettings) error {
	return b.saveErr
}

func TestUpdateHandlerFailures(t *testing.T) {
	failure := errors.New("database failure")
	valid := core.UpdateSettings{Repository: core.DefaultReleaseRepository}
	keyPath := filepath.Join(t.TempDir(), "s2d.db.sso-key")
	tests := []struct {
		name    string
		backend updateSettingsBackend
		keyPath string
		handler func(*Server) http.HandlerFunc
		method  string
		body    string
	}{
		{"status read", updateSettingsBackend{readErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.updatesStatus }, http.MethodGet, ""},
		{"check read", updateSettingsBackend{readErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.checkUpdates }, http.MethodPost, ""},
		{"settings read", updateSettingsBackend{readErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.saveUpdateSettings }, http.MethodPut, `{"repository":"owner/repo"}`},
		{"settings save", updateSettingsBackend{settings: valid, saveErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.saveUpdateSettings }, http.MethodPut, `{"repository":"owner/repo"}`},
		{"token read", updateSettingsBackend{readErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.saveUpdateToken }, http.MethodPut, `{"token":"value"}`},
		{"token repository", updateSettingsBackend{settings: core.UpdateSettings{Repository: "invalid"}}, keyPath, func(s *Server) http.HandlerFunc { return s.saveUpdateToken }, http.MethodPut, `{"token":"value"}`},
		{"token key", updateSettingsBackend{settings: valid}, filepath.Join(t.TempDir(), "missing", "key"), func(s *Server) http.HandlerFunc { return s.saveUpdateToken }, http.MethodPut, `{"token":"value"}`},
		{"token save", updateSettingsBackend{settings: valid, saveErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.saveUpdateToken }, http.MethodPut, `{"token":"value"}`},
		{"token remove read", updateSettingsBackend{readErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.removeUpdateToken }, http.MethodDelete, ""},
		{"token remove save", updateSettingsBackend{settings: valid, saveErr: failure}, keyPath, func(s *Server) http.HandlerFunc { return s.removeUpdateToken }, http.MethodDelete, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := &Server{store: test.backend, logger: discardLogger(), ssoKeyPath: test.keyPath}
			recorder := httptest.NewRecorder()
			test.handler(server)(recorder, directRequest(test.method, test.body, core.User{ID: "admin", Role: core.RoleAdmin}, nil))
			if recorder.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestAutomaticUpdateChecks(t *testing.T) {
	origin, client := releaseFixture(t)
	store := testSQLiteStore(t)
	var logs bytes.Buffer
	server := &Server{store: store, logger: slog.New(slog.NewJSONHandler(&logs, nil)), releaseHTTP: client}
	ctx := context.Background()

	// Disabled checks never contact the release source.
	if err := store.SaveUpdateSettings(ctx, core.UpdateSettings{Repository: origin + "/team/s2d", AutomaticChecks: false}); err != nil {
		t.Fatal(err)
	}
	server.automaticUpdateCheck(ctx)
	if !server.updates.lastChecked.IsZero() {
		t.Fatal("a disabled automatic check ran")
	}
	if err := store.SaveUpdateSettings(ctx, core.UpdateSettings{Repository: origin + "/team/s2d", AutomaticChecks: true}); err != nil {
		t.Fatal(err)
	}
	server.automaticUpdateCheck(ctx)
	if !strings.Contains(logs.String(), `"latest_version":"99.0.0","update_available":true`) {
		t.Fatalf("automatic check was not logged: %s", logs.String())
	}
	// A recent result for the same repository is not checked again.
	checked := server.updates.lastChecked
	server.automaticUpdateCheck(ctx)
	if !server.updates.lastChecked.Equal(checked) {
		t.Fatal("a check ran before the daily interval")
	}
	if err := store.SaveUpdateSettings(ctx, core.UpdateSettings{Repository: origin + "/team/missing", AutomaticChecks: true}); err != nil {
		t.Fatal(err)
	}
	server.automaticUpdateCheck(ctx)
	if !strings.Contains(logs.String(), `"msg":"update check failed"`) {
		t.Fatalf("automatic check failure was not logged: %s", logs.String())
	}
	(&Server{store: updateSettingsBackend{readErr: errors.New("database failure")}, logger: server.logger}).automaticUpdateCheck(ctx)
	if !strings.Contains(logs.String(), `"msg":"update settings unavailable"`) {
		t.Fatalf("settings failure was not logged: %s", logs.String())
	}
}

// countingBackend counts reads of update settings with automatic checks off.
type countingBackend struct {
	storeBackend
	count *atomic.Int64
}

func (b countingBackend) UpdateSettings(context.Context) (core.UpdateSettings, error) {
	b.count.Add(1)
	return core.UpdateSettings{Repository: core.DefaultReleaseRepository}, nil
}

func TestAutomaticUpdateCheckLoop(t *testing.T) {
	var checks atomic.Int64
	server := &Server{store: countingBackend{count: &checks}, logger: discardLogger()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		server.runAutomaticUpdateChecks(ctx, time.Millisecond, time.Millisecond)
		close(done)
	}()
	deadline := time.After(5 * time.Second)
	for checks.Load() < 2 {
		select {
		case <-deadline:
			t.Fatal("automatic checks did not repeat")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	<-done

	// New starts the loop for a Background context, and it stops with that
	// context long before the first scheduled check.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	testAppWithOptions(t, Options{Background: stopped})
}
