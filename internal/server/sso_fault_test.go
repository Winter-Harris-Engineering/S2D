package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
	"s2d/internal/store/sqlite"
)

var errSSOStore = errors.New("private database failure detail")

// Faults are injected at persistence boundaries. All successful operations,
// including identity resolution and flow consumption, use the real SQLite store.
type ssoFaultStore struct {
	storeBackend
	configurationErr, saveErr, hasErr, userErr, createFlowErr, consumeErr, resolveErr, sessionsErr, sessionErr, auditErr error
	configuration                                                                                                        *core.SSOConfiguration
	configCalls, configFailAt                                                                                            int
	emptySessions                                                                                                        bool
}

func (s *ssoFaultStore) SSOConfiguration(ctx context.Context) (core.SSOConfiguration, error) {
	s.configCalls++
	if s.configurationErr != nil || s.configCalls == s.configFailAt {
		return core.SSOConfiguration{}, errSSOStore
	}
	if s.configuration != nil {
		return *s.configuration, nil
	}
	return s.storeBackend.SSOConfiguration(ctx)
}
func (s *ssoFaultStore) SaveSSOConfiguration(ctx context.Context, cfg core.SSOConfiguration) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	return s.storeBackend.SaveSSOConfiguration(ctx, cfg)
}
func (s *ssoFaultStore) HasSSOIdentity(ctx context.Context, id string) (bool, error) {
	if s.hasErr != nil {
		return false, s.hasErr
	}
	return s.storeBackend.HasSSOIdentity(ctx, id)
}
func (s *ssoFaultStore) AuthUserByID(ctx context.Context, id string) (sqlite.AuthUser, error) {
	if s.userErr != nil {
		return sqlite.AuthUser{}, s.userErr
	}
	return s.storeBackend.AuthUserByID(ctx, id)
}
func (s *ssoFaultStore) CreateSSOFlow(ctx context.Context, flow core.SSOFlow) error {
	if s.createFlowErr != nil {
		return s.createFlowErr
	}
	return s.storeBackend.CreateSSOFlow(ctx, flow)
}
func (s *ssoFaultStore) ConsumeSSOFlow(ctx context.Context, hash string) (core.SSOFlow, error) {
	if s.consumeErr != nil {
		return core.SSOFlow{}, s.consumeErr
	}
	return s.storeBackend.ConsumeSSOFlow(ctx, hash)
}
func (s *ssoFaultStore) ResolveSSOIdentity(ctx context.Context, identity core.SSOIdentity, userID, revision, sessionHash string) (core.User, error) {
	if s.resolveErr != nil {
		return core.User{}, s.resolveErr
	}
	return s.storeBackend.ResolveSSOIdentity(ctx, identity, userID, revision, sessionHash)
}
func (s *ssoFaultStore) ListSessions(ctx context.Context, userID, hash string) ([]core.Session, error) {
	if s.sessionsErr != nil {
		return nil, s.sessionsErr
	}
	if s.emptySessions {
		return nil, nil
	}
	return s.storeBackend.ListSessions(ctx, userID, hash)
}
func (s *ssoFaultStore) CreateSession(ctx context.Context, hash, userID, kind string, expires time.Time) error {
	if s.sessionErr != nil {
		return s.sessionErr
	}
	return s.storeBackend.CreateSession(ctx, hash, userID, kind, expires)
}

func (s *ssoFaultStore) RecordAudit(ctx context.Context, actorID, action, targetType, targetID, targetName, detail string) error {
	if s.auditErr != nil {
		return s.auditErr
	}
	return s.storeBackend.RecordAudit(ctx, actorID, action, targetType, targetID, targetName, detail)
}

func ssoFaultServer(h *ssoHarness, store storeBackend) *Server {
	return &Server{store: store, publicURL: h.options.PublicURL, secureCookies: true, logger: h.options.Logger, ssoKeyPath: h.options.SSOKeyPath, ssoHTTPClient: h.options.SSOHTTPClient}
}

func TestSSOAdministrativeAndAccountStoreFailures(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	for _, tc := range []struct {
		name, method, body string
		handler            func(*Server) http.HandlerFunc
		fail               func(*ssoFaultStore)
	}{
		{"public status", "GET", "", func(s *Server) http.HandlerFunc { return s.ssoStatus }, func(f *ssoFaultStore) { f.configurationErr = errSSOStore }},
		{"admin get", "GET", "", func(s *Server) http.HandlerFunc { return s.getSSOConfiguration }, func(f *ssoFaultStore) { f.configurationErr = errSSOStore }},
		{"admin previous", "PUT", `{"tenantId":"` + ssoTestTenant + `","clientId":"` + ssoTestClient + `"}`, func(s *Server) http.HandlerFunc { return s.saveSSOConfiguration }, func(f *ssoFaultStore) { f.configurationErr = errSSOStore }},
		{"admin save", "PUT", `{"tenantId":"` + ssoTestTenant + `","clientId":"` + ssoTestClient + `"}`, func(s *Server) http.HandlerFunc { return s.saveSSOConfiguration }, func(f *ssoFaultStore) { f.saveErr = errSSOStore }},
		{"admin readback", "PUT", `{"enabled":true,"tenantId":"` + ssoTestTenant + `","clientId":"` + ssoTestClient + `"}`, func(s *Server) http.HandlerFunc { return s.saveSSOConfiguration }, func(f *ssoFaultStore) { f.configFailAt = 2 }},
		{"account identity", "GET", "", func(s *Server) http.HandlerFunc { return s.accountSSO }, func(f *ssoFaultStore) { f.hasErr = errSSOStore }},
		{"account user", "GET", "", func(s *Server) http.HandlerFunc { return s.accountSSO }, func(f *ssoFaultStore) { f.userErr = errSSOStore }},
		{"account configuration", "GET", "", func(s *Server) http.HandlerFunc { return s.accountSSO }, func(f *ssoFaultStore) { f.configurationErr = errSSOStore }},
		{"link user", "POST", `{"password":"` + ssoTestPassword + `"}`, func(s *Server) http.HandlerFunc { return s.linkSSO }, func(f *ssoFaultStore) { f.userErr = errSSOStore }},
		{"link sessions", "POST", `{"password":"` + ssoTestPassword + `"}`, func(s *Server) http.HandlerFunc { return s.linkSSO }, func(f *ssoFaultStore) { f.sessionsErr = errSSOStore }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &ssoFaultStore{storeBackend: h.store}
			tc.fail(backend)
			s := ssoFaultServer(h, backend)
			r := ssoRequest(t, s.requireAuth(tc.handler(s)), tc.method, "/", tc.body, h.admin)
			assertSSOStatus(t, r, 500)
			if strings.TrimSpace(r.Body.String()) != `{"detail":"an internal error occurred","status":500}` {
				t.Fatalf("store details exposed: %s", r.Body)
			}
		})
	}
	backend := &ssoFaultStore{storeBackend: h.store, emptySessions: true}
	s := ssoFaultServer(h, backend)
	assertSSOStatus(t, ssoRequest(t, s.requireAuth(http.HandlerFunc(s.linkSSO)), "POST", "/", map[string]string{"password": ssoTestPassword}, h.admin), 401)
}

func TestSSOConfigurationEncryptionFailureAndNilCredential(t *testing.T) {
	h := newSSOHarness(t)
	s := ssoFaultServer(h, h.store)
	s.ssoKeyPath = t.TempDir()
	r := ssoRequest(t, s.requireAuth(http.HandlerFunc(s.saveSSOConfiguration)), "PUT", "/", map[string]any{"enabled": true, "tenantId": ssoTestTenant, "clientId": ssoTestClient, "clientSecret": ssoTestSecret}, h.admin)
	assertSSOStatus(t, r, 500)
	assertSSORedacted(t, r.Body.String())
	backend := &ssoFaultStore{storeBackend: h.store, configuration: &core.SSOConfiguration{TenantID: ssoTestTenant, ClientID: ssoTestClient}}
	s = ssoFaultServer(h, backend)
	r = ssoRequest(t, s.requireAuth(http.HandlerFunc(s.saveSSOConfiguration)), "PUT", "/", map[string]any{"enabled": false, "tenantId": ssoTestTenant, "clientId": ssoTestClient}, h.admin)
	assertSSOStatus(t, r, 200)
	cfg, err := h.store.SSOConfiguration(context.Background())
	if err != nil || len(cfg.Secret) != 0 {
		t.Fatalf("empty credential was not stored: %+v %v", cfg, err)
	}
}

func TestSSOStartFailures(t *testing.T) {
	h := newSSOHarness(t)
	assertSSOFailure(t, ssoRequest(t, h.app, "GET", "/api/v1/auth/entra/start", nil), "/login", "unavailable")
	h.enable()
	for _, scenario := range []string{"configuration store", "discovery", "random", "flow store", "link unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			backend := &ssoFaultStore{storeBackend: h.store}
			s := ssoFaultServer(h, backend)
			switch scenario {
			case "configuration store", "link unavailable":
				backend.configurationErr = errSSOStore
			case "discovery":
				h.provider.discoveryFailure = true
				defer func() { h.provider.discoveryFailure = false }()
			case "random":
				old := newToken
				newToken = func(int) (string, string, error) { return "", "", errors.New("random unavailable") }
				defer func() { newToken = old }()
			case "flow store":
				backend.createFlowErr = errSSOStore
			}
			if scenario == "link unavailable" {
				r := ssoRequest(t, s.requireAuth(http.HandlerFunc(s.linkSSO)), "POST", "/", map[string]string{"password": ssoTestPassword}, h.admin)
				assertSSOStatus(t, r, 503)
				assertSSORedacted(t, r.Body.String())
				if r.Header().Get("Location") != "" {
					t.Fatal("POST failure redirected")
				}
			} else {
				reason := "unavailable"
				if scenario == "discovery" {
					reason = "configuration"
				}
				assertSSOFailure(t, ssoRequest(t, http.HandlerFunc(s.startSSO), "GET", "/", nil), "/login", reason)
			}
		})
	}
}

func TestSSOCallbackFaultsFailClosed(t *testing.T) {
	for _, scenario := range []string{"consume", "configuration", "disabled", "revision", "secret", "discovery", "resolve", "conflict", "session", "session random"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			flow := h.start("/")
			backend := &ssoFaultStore{storeBackend: h.store}
			s := ssoFaultServer(h, backend)
			reason := "unavailable"
			switch scenario {
			case "consume":
				backend.consumeErr = errSSOStore
				reason = "expired"
			case "configuration":
				backend.configurationErr = errSSOStore
			case "disabled", "revision":
				cfg, _ := h.store.SSOConfiguration(context.Background())
				backend.configuration = &cfg
				if scenario == "disabled" {
					cfg.Enabled = false
				} else {
					cfg.Revision = "different-revision"
				}
			case "secret":
				s.ssoKeyPath = t.TempDir()
				reason = "configuration"
			case "discovery":
				h.provider.discoveryFailure = true
				reason = "configuration"
			case "resolve":
				backend.resolveErr = errSSOStore
				reason = "denied"
			case "conflict":
				backend.resolveErr = core.ErrConflict
				reason = "conflict"
			case "session":
				backend.sessionErr = errSSOStore
			case "session random":
				old := newToken
				newToken = func(int) (string, string, error) { return "", "", errors.New("random unavailable") }
				defer func() { newToken = old }()
			}
			r := ssoRequest(t, http.HandlerFunc(s.completeSSO), "GET", flow.callback, nil, flow.state)
			assertSSOFailure(t, r, "/login", reason)
			if scenario != "consume" {
				assertSSOFailure(t, h.complete(flow, nil), "/login", "expired")
			}
			assertSSORedacted(t, h.logs.String())
		})
	}
}

func TestSSOConfigurationChangeInvalidatesPendingAndExchangedFlows(t *testing.T) {
	for _, scenario := range []string{"disable pending", "rotate pending", "disable during exchange", "rotate during exchange"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			flow := h.start("/")
			change := func() {
				if strings.HasPrefix(scenario, "disable") {
					assertSSOStatus(t, h.configure(false, ""), 200)
				} else {
					assertSSOStatus(t, h.configure(true, "new-client-secret"), 200)
				}
			}
			reason := "expired"
			if strings.Contains(scenario, "during") {
				h.provider.beforeToken = change
				reason = "denied"
			} else {
				change()
			}
			assertSSOFailure(t, h.complete(flow, nil), "/login", reason)
			users, _ := h.store.ListUsers(context.Background())
			if len(users) != 1 {
				t.Fatal("configuration change created identity")
			}
		})
	}
}

type ssoRoundTripper func(*http.Request) (*http.Response, error)

func (f ssoRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSSODefaultHTTPClientRejectsProviderRedirects(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	requests := 0
	http.DefaultTransport = ssoRoundTripper(func(r *http.Request) (*http.Response, error) {
		requests++
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > 10*time.Second {
			t.Fatalf("default provider request has no bounded timeout: %v, %v", deadline, ok)
		}
		if r.URL.Host != "login.microsoftonline.com" {
			t.Fatalf("provider redirect followed to %s", r.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://attacker.example/steal"}}, Body: io.NopCloser(strings.NewReader("provider-error-do-not-disclose")), Request: r}, nil
	})
	options := h.options
	options.SSOHTTPClient = nil
	assertSSOFailure(t, ssoRequest(t, New(h.store, options), "GET", "/api/v1/auth/entra/start", nil), "/login", "configuration")
	if requests != 1 {
		t.Fatalf("redirected provider requests=%d", requests)
	}
	assertSSORedacted(t, h.logs.String())
}

func TestSSOHTTPClientTimeoutAndCancellation(t *testing.T) {
	for _, phase := range []string{"discovery", "token"} {
		t.Run(phase, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			var flow ssoBrowserFlow
			if phase == "token" {
				flow = h.start("/")
			}
			client := &http.Client{Timeout: 20 * time.Millisecond, Transport: ssoRoundTripper(func(r *http.Request) (*http.Response, error) {
				if phase == "token" && !strings.HasSuffix(r.URL.Path, "/token") {
					return h.provider.RoundTrip(r)
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			})}
			opts := h.options
			opts.SSOHTTPClient = client
			app := New(h.store, opts)
			if phase == "discovery" {
				assertSSOFailure(t, ssoRequest(t, app, "GET", "/api/v1/auth/entra/start", nil), "/login", "configuration")
			} else {
				assertSSOFailure(t, ssoRequest(t, app, "GET", flow.callback, nil, flow.state), "/login", "identity")
				assertSSOFailure(t, h.complete(flow, nil), "/login", "expired")
			}
			assertSSORedacted(t, h.logs.String())
		})
	}
}

func TestSSORateLimitsCoverPublicFlowsAndPasswordLink(t *testing.T) {
	for _, endpoint := range []struct{ method, path string }{{"GET", "/api/v1/auth/entra/start"}, {"GET", ssoCallback}, {"POST", "/api/v1/account/sso/link"}} {
		t.Run(endpoint.path, func(t *testing.T) {
			h := newSSOHarness(t)
			options := h.options
			options.AuthAttemptsPerMinute = 1
			app := New(h.store, options)
			first := ssoRequest(t, app, endpoint.method, endpoint.path, `{}`, h.admin)
			if first.Code == 429 {
				t.Fatal("first attempt was limited")
			}
			second := ssoRequest(t, app, endpoint.method, endpoint.path, `{}`, h.admin)
			assertSSOStatus(t, second, 429)
			if second.Header().Get("Retry-After") != "60" {
				t.Fatalf("missing retry delay: %v", second.Header())
			}
			assertSSOStatus(t, ssoRequest(t, app, "GET", "/api/v1/auth/sso", nil), 200)
			assertSSOStatus(t, ssoRequest(t, app, "GET", "/api/v1/account/sso", nil, h.admin), 200)
		})
	}
}

func TestSSOStateStoresOnlyHashAndBindsPKCE(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	flow := h.start("/")
	if _, err := h.store.ConsumeSSOFlow(context.Background(), flow.state.Value); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("raw state persisted: %v", err)
	}
	stored, err := h.store.ConsumeSSOFlow(context.Background(), appauth.HashToken(flow.state.Value))
	if err != nil {
		t.Fatal(err)
	}
	if stored.ExpiresAt.Before(time.Now().Add(9*time.Minute)) || stored.ExpiresAt.After(time.Now().Add(11*time.Minute)) || stored.Nonce == "" || stored.Verifier == "" || stored.Nonce == flow.state.Value || stored.Verifier == flow.state.Value {
		t.Fatalf("unsafe flow: %+v", stored)
	}
	stored.StateHash = appauth.HashToken(flow.state.Value)
	stored.Verifier = strings.Repeat("x", 43)
	if err := h.store.CreateSSOFlow(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	assertSSOFailure(t, h.complete(flow, nil), "/login", "identity")
	assertSSOFailure(t, h.complete(flow, nil), "/login", "expired")
}

func TestSSOExplicitLinkAuditTracksPersistedConnection(t *testing.T) {
	for _, scenario := range []string{"success", "provider failure", "resolution failure", "session failure", "audit failure"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			ctx := context.Background()
			admin, err := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
			if err != nil {
				t.Fatal(err)
			}
			h.provider.claims = func(c map[string]any) { c["email"] = admin.Email }
			flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
			backend := &ssoFaultStore{storeBackend: h.store}
			s := ssoFaultServer(h, backend)
			reason := ""
			switch scenario {
			case "provider failure":
				h.provider.badSignature = true
				reason = "identity"
			case "resolution failure":
				backend.resolveErr = core.ErrConflict
				reason = "conflict"
			case "session failure":
				backend.sessionErr = errSSOStore
				reason = "unavailable"
			case "audit failure":
				backend.auditErr = errSSOStore
			}
			r := ssoRequest(t, http.HandlerFunc(s.completeSSO), "GET", flow.callback, nil, flow.state, h.admin)
			if reason == "" {
				assertSSOStatus(t, r, 302)
			} else {
				assertSSOFailure(t, r, "/account", reason)
			}
			events, err := h.store.ListAudit(ctx)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, event := range events {
				if event.Action != "user.sso_linked" {
					continue
				}
				count++
				if event.Actor == nil || event.Actor.ID != admin.ID || event.TargetType != "user" || event.TargetID != admin.ID || event.TargetName != "Microsoft Person" || event.Detail != "Connected Microsoft sign-in" {
					t.Fatalf("incorrect link audit: %+v", event)
				}
			}
			want := 0
			if scenario == "success" || scenario == "session failure" {
				want = 1
			}
			if count != want {
				t.Fatalf("link audit count=%d want=%d", count, want)
			}
			linked, err := h.store.HasSSOIdentity(ctx, admin.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantLinked := scenario == "success" || scenario == "session failure" || scenario == "audit failure"
			if linked != wantLinked {
				t.Fatalf("persisted link=%v want=%v", linked, wantLinked)
			}
			if scenario == "audit failure" && !strings.Contains(h.logs.String(), "audit event failed") {
				t.Fatal("audit failure was not logged")
			}
			assertSSORedacted(t, h.logs.String())
		})
	}
}
