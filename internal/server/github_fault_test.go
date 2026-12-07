package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

type githubFaultStore struct {
	*ssoFaultStore
	configuration                                                        *core.GitHubConfiguration
	configurationErr, saveErr, hasErr, createErr, consumeErr, resolveErr error
	configCalls, configFailAt                                            int
}

func (f *githubFaultStore) GitHubConfiguration(ctx context.Context) (core.GitHubConfiguration, error) {
	f.configCalls++
	if f.configurationErr != nil || f.configCalls == f.configFailAt {
		return core.GitHubConfiguration{}, errSSOStore
	}
	if f.configuration != nil {
		return *f.configuration, nil
	}
	return f.storeBackend.GitHubConfiguration(ctx)
}
func (f *githubFaultStore) SaveGitHubConfiguration(ctx context.Context, cfg core.GitHubConfiguration) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	return f.storeBackend.SaveGitHubConfiguration(ctx, cfg)
}
func (f *githubFaultStore) HasGitHubIdentity(ctx context.Context, userID string) (bool, error) {
	if f.hasErr != nil {
		return false, f.hasErr
	}
	return f.storeBackend.HasGitHubIdentity(ctx, userID)
}
func (f *githubFaultStore) CreateGitHubFlow(ctx context.Context, flow core.SSOFlow) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.storeBackend.CreateGitHubFlow(ctx, flow)
}
func (f *githubFaultStore) ConsumeGitHubFlow(ctx context.Context, stateHash string) (core.SSOFlow, error) {
	if f.consumeErr != nil {
		return core.SSOFlow{}, f.consumeErr
	}
	return f.storeBackend.ConsumeGitHubFlow(ctx, stateHash)
}
func (f *githubFaultStore) ResolveGitHubIdentity(ctx context.Context, identity core.SSOIdentity, userID, revision, sessionHash string) (core.User, error) {
	if f.resolveErr != nil {
		return core.User{}, f.resolveErr
	}
	return f.storeBackend.ResolveGitHubIdentity(ctx, identity, userID, revision, sessionHash)
}

func newGitHubFaultStore(h *ssoHarness) *githubFaultStore {
	return &githubFaultStore{ssoFaultStore: &ssoFaultStore{storeBackend: h.store}}
}

func TestGitHubConfigurationAndAccountFaults(t *testing.T) {
	h, _ := githubHarness(t)
	body := map[string]any{"enabled": false, "mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret}
	for _, tc := range []struct {
		name    string
		handler func(*Server) http.HandlerFunc
		method  string
		input   any
		fail    func(*githubFaultStore)
	}{
		{"public status", func(s *Server) http.HandlerFunc { return s.ssoStatus }, "GET", nil, func(f *githubFaultStore) { f.configurationErr = errSSOStore }},
		{"admin Microsoft settings", func(s *Server) http.HandlerFunc { return s.getSSOConfiguration }, "GET", nil, func(f *githubFaultStore) { f.configurationErr = errSSOStore }},
		{"admin GitHub settings", func(s *Server) http.HandlerFunc { return s.getGitHubConfiguration }, "GET", nil, func(f *githubFaultStore) { f.configurationErr = errSSOStore }},
		{"admin GitHub previous", func(s *Server) http.HandlerFunc { return s.saveGitHubConfiguration }, "PUT", body, func(f *githubFaultStore) { f.configurationErr = errSSOStore }},
		{"admin GitHub save", func(s *Server) http.HandlerFunc { return s.saveGitHubConfiguration }, "PUT", body, func(f *githubFaultStore) { f.saveErr = errSSOStore }},
		{"admin GitHub readback", func(s *Server) http.HandlerFunc { return s.saveGitHubConfiguration }, "PUT", body, func(f *githubFaultStore) { f.configFailAt = 2 }},
		{"account config", func(s *Server) http.HandlerFunc { return s.accountSSO }, "GET", nil, func(f *githubFaultStore) { f.configurationErr = errSSOStore }},
		{"account identity", func(s *Server) http.HandlerFunc { return s.accountSSO }, "GET", nil, func(f *githubFaultStore) { f.hasErr = errSSOStore }},
		{"link user", func(s *Server) http.HandlerFunc { return s.linkGitHub }, "POST", map[string]string{"password": ssoTestPassword}, func(f *githubFaultStore) { f.userErr = errSSOStore }},
		{"link sessions", func(s *Server) http.HandlerFunc { return s.linkGitHub }, "POST", map[string]string{"password": ssoTestPassword}, func(f *githubFaultStore) { f.sessionsErr = errSSOStore }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGitHubFaultStore(h)
			tc.fail(f)
			s := ssoFaultServer(h, f)
			r := ssoRequest(t, s.requireAuth(tc.handler(s)), tc.method, "/", tc.input, h.admin)
			assertSSOStatus(t, r, 500)
			assertSSORedacted(t, r.Body.String())
		})
	}
	for _, tc := range []struct {
		handler func(*Server) http.HandlerFunc
		method  string
		input   any
	}{
		{func(s *Server) http.HandlerFunc { return s.saveGitHubConfiguration }, "PUT", "{bad"},
		{func(s *Server) http.HandlerFunc { return s.linkGitHub }, "POST", "{bad"},
	} {
		s := ssoFaultServer(h, h.store)
		assertSSOStatus(t, ssoRequest(t, s.requireAuth(tc.handler(s)), tc.method, "/", tc.input, h.admin), 400)
	}
	s := ssoFaultServer(h, h.store)
	assertSSOStatus(t, ssoRequest(t, s.requireAuth(http.HandlerFunc(s.linkGitHub)), "POST", "/", map[string]string{"password": "wrong"}, h.admin), 401)
	f := newGitHubFaultStore(h)
	f.emptySessions = true
	s = ssoFaultServer(h, f)
	assertSSOStatus(t, ssoRequest(t, s.requireAuth(http.HandlerFunc(s.linkGitHub)), "POST", "/", map[string]string{"password": ssoTestPassword}, h.admin), 401)
}

func TestGitHubConfigurationValidationAndEncryption(t *testing.T) {
	h, _ := githubHarness(t)
	put := func(s *Server, body any) int {
		return ssoRequest(t, s.requireAuth(http.HandlerFunc(s.saveGitHubConfiguration)), "PUT", "/", body, h.admin).Code
	}
	s := ssoFaultServer(h, h.store)
	for _, body := range []map[string]any{
		{"mode": "enterprise", "enterpriseUrl": "http://insecure.test", "clientId": githubTestClient},
		{"mode": "public", "clientId": "bad"},
		{"mode": "public", "clientId": githubTestClient, "clientSecret": strings.Repeat("x", 4097)},
		{"mode": "public", "clientId": githubTestClient, "enabled": true},
	} {
		if got := put(s, body); got != 400 {
			t.Fatalf("invalid config status: %d", got)
		}
	}
	s.ssoKeyPath = t.TempDir()
	if got := put(s, map[string]any{"mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret}); got != 500 {
		t.Fatalf("key failure: %d", got)
	}
	s = ssoFaultServer(h, h.store)
	s.publicURL = "http://s2d.example.test"
	if got := put(s, map[string]any{"mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret, "enabled": true}); got != 400 {
		t.Fatalf("public URL failure: %d", got)
	}
	f := newGitHubFaultStore(h)
	f.configuration = &core.GitHubConfiguration{Mode: "public", ClientID: githubTestClient}
	s = ssoFaultServer(h, f)
	if got := put(s, map[string]any{"mode": "public", "clientId": githubTestClient}); got != 200 {
		t.Fatalf("empty secret save: %d", got)
	}
}

func TestGitHubStartFaults(t *testing.T) {
	h, _ := githubHarness(t)
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/auth/github/start", nil), 303)
	config := map[string]any{"enabled": true, "mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret}
	assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", config, h.admin), 200)
	for _, stage := range []string{"configuration", "secret", "client", "random", "flow", "link unavailable"} {
		t.Run(stage, func(t *testing.T) {
			f := newGitHubFaultStore(h)
			s := ssoFaultServer(h, f)
			switch stage {
			case "configuration", "link unavailable":
				f.configurationErr = errSSOStore
			case "secret":
				s.ssoKeyPath = t.TempDir()
			case "client":
				cfg, _ := h.store.GitHubConfiguration(context.Background())
				cfg.Mode = "unsupported"
				cfg.Secret, _ = appauth.EncryptSSOSecret(s.ssoKeyPath, ssoTestSecret, githubSecretContext(cfg))
				f.configuration = &cfg
			case "random":
				old := newToken
				newToken = func(int) (string, string, error) { return "", "", errors.New("random unavailable") }
				defer func() { newToken = old }()
			case "flow":
				f.createErr = errSSOStore
			}
			if stage == "link unavailable" {
				r := ssoRequest(t, s.requireAuth(http.HandlerFunc(s.linkGitHub)), "POST", "/", map[string]string{"password": ssoTestPassword}, h.admin)
				assertSSOStatus(t, r, 503)
			} else {
				r := ssoRequest(t, http.HandlerFunc(s.startGitHub), "GET", "/?returnTo=%2Fprojects", nil)
				assertSSOStatus(t, r, 303)
				if !strings.Contains(r.Header().Get("Location"), "githubError=") {
					t.Fatalf("failure redirect: %v", r.Header())
				}
			}
		})
	}
}

func TestGitHubCallbackFaults(t *testing.T) {
	for _, stage := range []string{"bad state", "consume", "provider denied", "missing code", "configuration", "disabled", "revision", "link session", "secret", "client", "token", "resolve", "session"} {
		t.Run(stage, func(t *testing.T) {
			h, p := githubHarness(t)
			config := map[string]any{"enabled": true, "mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret}
			assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", config, h.admin), 200)
			state, cookie := githubStart(t, h, p, false)
			f := newGitHubFaultStore(h)
			s := ssoFaultServer(h, f)
			code := "valid-code"
			extra := []*http.Cookie{}
			switch stage {
			case "bad state":
				state = "bad"
			case "consume":
				f.consumeErr = errSSOStore
			case "provider denied":
				code = ""
			case "missing code":
				code = ""
			case "configuration":
				f.configurationErr = errSSOStore
			case "disabled", "revision":
				cfg, _ := h.store.GitHubConfiguration(context.Background())
				if stage == "disabled" {
					cfg.Enabled = false
				} else {
					cfg.Revision = "changed"
				}
				f.configuration = &cfg
			case "link session":
				// A link flow must still belong to its initiating browser session.
				state, cookie = githubStart(t, h, p, true)
			case "secret":
				s.ssoKeyPath = t.TempDir()
			case "client":
				cfg, _ := h.store.GitHubConfiguration(context.Background())
				cfg.Mode = "unsupported"
				cfg.Secret, _ = appauth.EncryptSSOSecret(s.ssoKeyPath, ssoTestSecret, githubSecretContext(cfg))
				f.configuration = &cfg
			case "token":
				p.status = 400
			case "resolve":
				f.resolveErr = errSSOStore
			case "session":
				f.sessionErr = errSSOStore
			}
			path := "/api/v1/auth/github/callback?state=" + url.QueryEscape(state) + "&code=" + code
			if stage == "provider denied" {
				path += "&error=access_denied"
			}
			cookies := append([]*http.Cookie{cookie}, extra...)
			r := ssoRequest(t, http.HandlerFunc(s.completeGitHub), "GET", path, nil, cookies...)
			assertSSOStatus(t, r, 303)
			if !strings.Contains(r.Header().Get("Location"), "githubError=") {
				t.Fatalf("fault did not redirect to safe error: %v", r.Header())
			}
		})
	}
}
