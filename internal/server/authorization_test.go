package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestAPIRouteAuthentication(t *testing.T) {
	fixture := newAPIFixture(t)
	routes, ok := fixture.app.(chi.Routes)
	if !ok {
		t.Fatal("API handler does not expose its registered routes")
	}

	public := map[string]bool{
		"GET /api/v1/health":               true,
		"GET /api/v1/ready":                true,
		"GET /api/v1/setup":                true,
		"POST /api/v1/setup":               true,
		"POST /api/v1/auth/login":          true,
		"POST /api/v1/auth/logout":         true,
		"GET /api/v1/auth/sso":             true,
		"GET /api/v1/auth/entra/start":     true,
		"GET /api/v1/auth/entra/callback":  true,
		"GET /api/v1/auth/github/start":    true,
		"GET /api/v1/auth/github/callback": true,
		"POST /api/v1/auth/device/start":   true,
		"POST /api/v1/auth/device/token":   true,
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	err := chi.Walk(routes, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(pattern, "/api/v1/") || public[method+" "+pattern] {
			return nil
		}
		path := param.ReplaceAllString(pattern, "1")
		t.Run(method+" "+pattern, func(t *testing.T) {
			status, body, _ := perform(t, fixture.app, method, path, nil, "")
			if status != http.StatusUnauthorized {
				t.Errorf("anonymous status = %d, want 401: %s", status, body)
			}
			if strings.HasPrefix(pattern, "/api/v1/admin/") {
				status, body, _ = perform(t, fixture.app, method, path, nil, fixture.userCookie)
				if status != http.StatusForbidden {
					t.Errorf("ordinary user status = %d, want 403: %s", status, body)
				}
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
