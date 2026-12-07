package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"s2d/internal/store/sqlite"
)

func TestSecureCookieOnHTTPSConfiguredBootstrap(t *testing.T) {
	store, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	app := New(store, Options{PublicURL: "https://s2d.example.test", SecureCookies: true, SetupToken: testSetupToken, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup", bytes.NewBufferString(`{"setupToken":"`+testSetupToken+`","displayName":"Administrator","email":"admin@example.test","password":"correct horse battery staple"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://s2d.example.test")
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("setup status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	cookie := recorder.Result().Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "Secure") || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Lax") {
		t.Fatalf("bootstrap cookie lacks production attributes: %q", cookie)
	}
}
