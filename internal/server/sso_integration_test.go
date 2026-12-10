package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

func TestSSOConfigurationAuthorizationRedactionAndRotation(t *testing.T) {
	h := newSSOHarness(t)
	ctx := context.Background()
	r := ssoRequest(t, h.app, "GET", "/api/v1/auth/sso", nil)
	assertSSOStatus(t, r, 200)
	if strings.TrimSpace(r.Body.String()) != `{"enabled":false,"githubEnabled":false}` || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public status: %s %v", r.Body, r.Header())
	}
	for _, endpoint := range []struct{ method, path string }{{"GET", "/api/v1/admin/sso"}, {"PUT", "/api/v1/admin/sso"}, {"GET", "/api/v1/account/sso"}, {"POST", "/api/v1/account/sso/link"}} {
		assertSSOStatus(t, ssoRequest(t, h.app, endpoint.method, endpoint.path, `{}`), 401)
	}
	ordinary, err := h.store.CreateUser(ctx, "Local Person", "local@example.test", "hash", core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.CreateSession(ctx, appauth.HashToken("ordinary-browser"), ordinary.ID, "browser", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	ordinaryCookie := &http.Cookie{Name: sessionCookie, Value: "ordinary-browser"}
	for _, method := range []string{"GET", "PUT"} {
		assertSSOStatus(t, ssoRequest(t, h.app, method, "/api/v1/admin/sso", `{}`, ordinaryCookie), 403)
	}
	r = ssoRequest(t, h.app, "GET", "/api/v1/admin/sso", nil, h.admin)
	assertSSOStatus(t, r, 200)
	if !strings.Contains(r.Body.String(), `"secretConfigured":false`) || !strings.Contains(r.Body.String(), `"secretAvailable":false`) || !strings.Contains(r.Body.String(), `"redirectUri":"`+ssoTestOrigin+ssoCallback+`"`) {
		t.Fatalf("initial configuration: %s", r.Body)
	}
	r = ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"enabled": true, "tenantId": " " + strings.ToUpper(ssoTestTenant) + " ", "clientId": " " + strings.ToUpper(ssoTestClient) + " ", "clientSecret": ssoTestSecret}, h.admin)
	assertSSOStatus(t, r, 200)
	first, err := h.store.SSOConfiguration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.TenantID != ssoTestTenant || first.ClientID != ssoTestClient || first.Revision == "" || bytes.Contains(first.Secret, []byte(ssoTestSecret)) {
		t.Fatalf("bad persisted configuration: %+v", first)
	}
	if strings.Contains(r.Body.String(), base64.StdEncoding.EncodeToString(first.Secret)) || strings.Contains(r.Body.String(), first.Revision) || !strings.Contains(r.Body.String(), `"secretAvailable":true`) {
		t.Fatalf("configuration redaction: %s", r.Body)
	}
	assertSSORedacted(t, r.Body.String())
	r = h.configure(true, "")
	assertSSOStatus(t, r, 200)
	retained, _ := h.store.SSOConfiguration(ctx)
	if !bytes.Equal(retained.Secret, first.Secret) || retained.Revision == first.Revision {
		t.Fatal("blank secret did not retain credential with a fresh revision")
	}
	r = h.configure(true, "rotated-secret-do-not-disclose")
	assertSSOStatus(t, r, 200)
	rotated, _ := h.store.SSOConfiguration(ctx)
	plain, err := appauth.DecryptSSOSecret(h.options.SSOKeyPath, rotated.Secret, rotated.TenantID+":"+rotated.ClientID)
	if err != nil || plain != "rotated-secret-do-not-disclose" || bytes.Equal(rotated.Secret, retained.Secret) || strings.Contains(r.Body.String(), plain) {
		t.Fatal("secret rotation failed or leaked")
	}
	h.provider.secret = plain
	flow := h.start("/projects?filter=mine")
	assertSSOStatus(t, h.complete(flow, nil), 302)
	r = ssoRequest(t, h.app, "GET", "/api/v1/auth/sso", nil)
	if strings.TrimSpace(r.Body.String()) != `{"enabled":true,"githubEnabled":false}` {
		t.Fatalf("public configuration leaked: %s", r.Body)
	}
	// A registration change never reuses a credential bound to the old IDs.
	r = ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"enabled": true, "tenantId": ssoTestTenant, "clientId": "33333333-3333-4333-8333-333333333333"}, h.admin)
	assertSSOStatus(t, r, 400)
	r = ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"enabled": false, "tenantId": ssoTestTenant, "clientId": "33333333-3333-4333-8333-333333333333"}, h.admin)
	assertSSOStatus(t, r, 200)
	changed, _ := h.store.SSOConfiguration(ctx)
	if changed.Enabled || len(changed.Secret) != 0 {
		t.Fatal("changed registration retained the old secret")
	}
	audit, err := h.store.ListAudit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	admin, _ := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
	for _, event := range audit {
		data, _ := json.Marshal(event)
		assertSSORedacted(t, string(data))
		if strings.Contains(string(data), "rotated-secret") {
			t.Fatal("audit leaked rotated credential")
		}
		if event.Action == "sso.configuration_updated" {
			count++
			if event.Actor == nil || event.Actor.ID != admin.ID {
				t.Fatalf("audit actor: %+v", event)
			}
		}
	}
	if count != 4 {
		t.Fatalf("configuration audit count=%d", count)
	}
	assertSSORedacted(t, h.logs.String())
}

func TestSSOConfigurationValidationAndMissingKey(t *testing.T) {
	h := newSSOHarness(t)
	for _, body := range []any{`{`, `{"unknown":true}`, map[string]any{"tenantId": "common", "clientId": ssoTestClient}, map[string]any{"tenantId": "00000000-0000-0000-0000-000000000000", "clientId": ssoTestClient}, map[string]any{"tenantId": ssoTestTenant, "clientId": "{22222222-2222-4222-8222-222222222222}"}, map[string]any{"tenantId": ssoTestTenant, "clientId": ssoTestClient, "clientSecret": strings.Repeat("x", 4097)}} {
		assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", body, h.admin), 400)
	}
	assertSSOStatus(t, h.configure(true, ""), 400)
	h.enable()
	if err := os.Remove(h.options.SSOKeyPath); err != nil {
		t.Fatal(err)
	}
	r := ssoRequest(t, h.app, "GET", "/api/v1/admin/sso", nil, h.admin)
	if !strings.Contains(r.Body.String(), `"secretConfigured":true`) || !strings.Contains(r.Body.String(), `"secretAvailable":false`) {
		t.Fatalf("missing-key status: %s", r.Body)
	}
	assertSSOStatus(t, h.configure(true, ""), 400)
	assertSSOFailure(t, ssoRequest(t, h.app, "GET", "/api/v1/auth/entra/start", nil), "/login", "configuration")
	assertSSOStatus(t, h.configure(false, ""), 200)
	assertSSOStatus(t, h.configure(true, ssoTestSecret), 200)
	assertSSOStatus(t, h.complete(h.start("/"), nil), 302)
}

func TestSSOConfigurationRequiresHTTPSOrHTTPLoopback(t *testing.T) {
	h := newSSOHarness(t)
	for _, origin := range []string{"http://public.example", "ftp://localhost", "https://", "://bad", "https://user:password@public.example", "https://public.example?x=y", "https://public.example#fragment"} {
		t.Run(origin, func(t *testing.T) {
			opts := h.options
			opts.PublicURL = origin
			app := New(h.store, opts)
			r := httptest.NewRequest("PUT", "/api/v1/admin/sso", strings.NewReader(`{"enabled":true,"tenantId":"`+ssoTestTenant+`","clientId":"`+ssoTestClient+`","clientSecret":"`+ssoTestSecret+`"}`))
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(h.admin)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			assertSSOStatus(t, w, 400)
		})
	}
	for _, origin := range []string{"https://public.example", "http://localhost:8080", "http://127.0.0.1:8080", "http://127.0.0.2", "http://[::1]:8080"} {
		t.Run(origin, func(t *testing.T) {
			s := &Server{store: h.store, publicURL: origin, ssoKeyPath: h.options.SSOKeyPath, logger: discardLogger()}
			w := httptest.NewRecorder()
			s.saveSSOConfiguration(w, directRequest("PUT", `{"enabled":true,"tenantId":"`+ssoTestTenant+`","clientId":"`+ssoTestClient+`","clientSecret":"`+ssoTestSecret+`"}`, core.User{}, nil))
			assertSSOStatus(t, w, 200)
		})
	}
}

func TestSSOJITOrdinaryAccessAndExistingPasswordAccounts(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	ctx := context.Background()
	admin, _ := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
	before, _ := h.store.AuthUserByID(ctx, admin.ID)
	org, err := h.store.CreateOrganization(ctx, "Private Organization")
	if err != nil {
		t.Fatal(err)
	}
	project, err := h.store.CreateProject(ctx, admin.ID, org.ID, true, "Private Project", "")
	if err != nil {
		t.Fatal(err)
	}
	// A plain anchor, such as a comment link's, survives sign-in.
	flow := h.start("/projects?filter=mine#comment-1f2e")
	r := h.complete(flow, nil)
	assertSSOStatus(t, r, 302)
	if r.Header().Get("Location") != "/projects?filter=mine#comment-1f2e" || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("callback headers: %v", r.Header())
	}
	cleared := ssoResponseCookie(t, r, ssoCookie)
	if cleared.MaxAge != -1 || cleared.Value != "" || !cleared.Secure || !cleared.HttpOnly || cleared.SameSite != http.SameSiteLaxMode || cleared.Path != flow.state.Path {
		t.Fatalf("state not securely cleared: %+v", cleared)
	}
	loggedIn := ssoResponseCookie(t, r, sessionCookie)
	if !loggedIn.HttpOnly || !loggedIn.Secure || loggedIn.Path != "/" || loggedIn.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unsafe session cookie: %+v", loggedIn)
	}
	user, err := h.store.SessionUser(ctx, appauth.HashToken(loggedIn.Value))
	if err != nil || user.Role != core.RoleUser || user.Disabled || user.Email != "person@example.test" || user.ID == admin.ID {
		t.Fatalf("JIT user=%+v err=%v", user, err)
	}
	authUser, _ := h.store.AuthUserByID(ctx, user.ID)
	if authUser.PasswordHash != "" {
		t.Fatal("JIT assigned a password")
	}
	for _, path := range []string{"/api/v1/organizations", "/api/v1/projects", "/api/v1/teams"} {
		r = ssoRequest(t, h.app, "GET", path, nil, loggedIn)
		assertSSOStatus(t, r, 200)
		if strings.Contains(r.Body.String(), org.ID) || strings.Contains(r.Body.String(), project.ID) {
			t.Fatalf("JIT inherited access: %s", r.Body)
		}
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/organizations/"+org.ID, nil, loggedIn), 404)
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/projects/"+project.ID, nil, loggedIn), 404)
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/admin/users", nil, loggedIn), 403)
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/projects", map[string]string{"name": "Unauthorized Project", "organizationId": org.ID}, loggedIn), 403)
	r = ssoRequest(t, h.app, "GET", "/api/v1/account/sso", nil, loggedIn)
	if strings.TrimSpace(r.Body.String()) != `{"enabled":true,"githubEnabled":false,"githubLinked":false,"linked":true,"passwordLogin":false}` {
		t.Fatalf("JIT account sign-in: %s", r.Body)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, loggedIn), 401)
	assertSSOFailure(t, h.complete(flow, nil), "/login", "expired")
	if h.provider.exchanges != 1 || h.provider.keys != 1 || h.provider.lastVerifier == "" {
		t.Fatalf("provider not fully verified: %+v", h.provider)
	}
	h.provider.claims = func(claims map[string]any) {
		claims["name"] = "Updated Person"
		claims["email"] = "updated@example.test"
	}
	r = h.complete(h.start("/"), nil)
	assertSSOStatus(t, r, 302)
	returning, _ := h.store.SessionUser(ctx, appauth.HashToken(ssoResponseCookie(t, r, sessionCookie).Value))
	if returning.ID != user.ID || returning.DisplayName != "Updated Person" || returning.Email != "updated@example.test" {
		t.Fatalf("identity was not stable: %+v", returning)
	}
	users, _ := h.store.ListUsers(ctx)
	if len(users) != 2 {
		t.Fatalf("duplicate JIT users: %v", users)
	}
	after, _ := h.store.AuthUserByID(ctx, admin.ID)
	if after.PasswordHash != before.PasswordHash {
		t.Fatal("existing password account changed")
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": admin.Email, "password": ssoTestPassword}), 200)
	if _, err := h.store.UpdateUser(ctx, user.ID, core.RoleUser, true); err != nil {
		t.Fatal(err)
	}
	assertSSOFailure(t, h.complete(h.start("/"), nil), "/login", "denied")
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/me", nil, loggedIn), 401)
	assertSSORedacted(t, h.logs.String())
}

func TestSSONeverAutoLinksEmail(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	h.provider.claims = func(c map[string]any) { c["email"] = "ADMIN@example.test" }
	assertSSOFailure(t, h.complete(h.start("/"), nil), "/login", "conflict")
	users, _ := h.store.ListUsers(context.Background())
	if len(users) != 1 {
		t.Fatalf("email collision created account: %v", users)
	}
	linked, err := h.store.HasSSOIdentity(context.Background(), users[0].ID)
	if err != nil || linked {
		t.Fatalf("email was auto-linked: %v %v", linked, err)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.test", "password": ssoTestPassword}), 200)
}

func TestSSOExplicitLinkRequiresCurrentPasswordAndBrowser(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	ctx := context.Background()
	admin, _ := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
	before, _ := h.store.AuthUserByID(ctx, admin.ID)
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", `{`, h.admin), 400)
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", `{"password":"wrong"}`, h.admin), 401)
	for _, tc := range []struct {
		name, bearer string
		cookie       *http.Cookie
	}{{"bearer only", h.admin.Value, nil}, {"unrelated cookie", h.admin.Value, &http.Cookie{Name: sessionCookie, Value: "other"}}} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/account/sso/link", strings.NewReader(`{"password":"`+ssoTestPassword+`"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+tc.bearer)
			if tc.cookie != nil {
				r.AddCookie(tc.cookie)
			}
			w := httptest.NewRecorder()
			h.app.ServeHTTP(w, r)
			assertSSOStatus(t, w, 401)
		})
	}
	if err := h.store.CreateSession(ctx, appauth.HashToken("cli-token"), admin.ID, "cli", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, &http.Cookie{Name: sessionCookie, Value: "cli-token"}), 401)
	if h.provider.discoveries != 0 {
		t.Fatal("unauthorized link reached provider")
	}
	r := ssoRequest(t, h.app, "GET", "/api/v1/account/sso", nil, h.admin)
	if strings.TrimSpace(r.Body.String()) != `{"enabled":true,"githubEnabled":false,"githubLinked":false,"linked":false,"passwordLogin":true}` {
		t.Fatalf("local account status: %s", r.Body)
	}
	h.provider.claims = func(c map[string]any) { c["email"] = "admin@example.test" }
	flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
	r = h.complete(flow, h.admin)
	assertSSOStatus(t, r, 302)
	if r.Header().Get("Location") != "/account" {
		t.Fatalf("link redirect=%s", r.Header().Get("Location"))
	}
	linkedUser, _ := h.store.SessionUser(ctx, appauth.HashToken(ssoResponseCookie(t, r, sessionCookie).Value))
	if linkedUser.ID != admin.ID || linkedUser.Role != core.RoleAdmin {
		t.Fatalf("explicit link replaced local account: %+v", linkedUser)
	}
	after, _ := h.store.AuthUserByID(ctx, admin.ID)
	if before.PasswordHash != after.PasswordHash {
		t.Fatal("link changed password")
	}
	r = ssoRequest(t, h.app, "GET", "/api/v1/account/sso", nil, h.admin)
	if !strings.Contains(r.Body.String(), `"linked":true`) || !strings.Contains(r.Body.String(), `"passwordLogin":true`) {
		t.Fatalf("linked status: %s", r.Body)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.test", "password": ssoTestPassword}), 200)
	assertSSOStatus(t, h.complete(h.start("/"), nil), 302)
}

func TestSSOLinkCallbackBoundToOriginalBrowserSession(t *testing.T) {
	for _, scenario := range []string{"missing", "other user", "another session same user", "revoked", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			ctx := context.Background()
			flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
			cookie := h.admin
			target := "/account"
			admin, _ := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
			switch scenario {
			case "missing":
				cookie = nil
				target = "/login"
			case "other user":
				user, err := h.store.CreateUser(ctx, "Other User", "other@example.test", "hash", core.RoleUser)
				if err != nil {
					t.Fatal(err)
				}
				if err := h.store.CreateSession(ctx, appauth.HashToken("other"), user.ID, "browser", time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
				cookie = &http.Cookie{Name: sessionCookie, Value: "other"}
			case "another session same user":
				r := ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.test", "password": ssoTestPassword})
				assertSSOStatus(t, r, 200)
				cookie = ssoResponseCookie(t, r, sessionCookie)
			case "revoked":
				if err := h.store.DeleteSession(ctx, appauth.HashToken(h.admin.Value)); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				if _, err := h.store.CreateUser(ctx, "Second Admin", "second@example.test", "hash", core.RoleAdmin); err != nil {
					t.Fatal(err)
				}
				if _, err := h.store.UpdateUser(ctx, admin.ID, core.RoleAdmin, true); err != nil {
					t.Fatal(err)
				}
			}
			assertSSOFailure(t, h.complete(flow, cookie), target, "expired")
			if h.provider.exchanges != 0 {
				t.Fatal("unbound link exchanged a code")
			}
			linked, _ := h.store.HasSSOIdentity(ctx, admin.ID)
			if linked {
				t.Fatal("unbound browser linked identity")
			}
		})
	}
}

func TestSSOLinkSessionInvalidatedDuringSignedTokenExchange(t *testing.T) {
	for _, scenario := range []string{"revoked", "password reset", "expired", "changed to cli", "changed user"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			ctx := context.Background()
			originalHash := appauth.HashToken(h.admin.Value)
			admin, err := h.store.SessionUser(ctx, originalHash)
			if err != nil {
				t.Fatal(err)
			}
			h.provider.claims = func(c map[string]any) { c["email"] = admin.Email }
			flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
			h.provider.beforeToken = func() {
				if scenario == "password reset" {
					hash, err := appauth.HashPassword("replacement current password")
					if err != nil {
						t.Fatal(err)
					}
					if err := h.store.ResetUserPassword(ctx, admin.ID, hash); err != nil {
						t.Fatal(err)
					}
					return
				}
				if err := h.store.DeleteSession(ctx, originalHash); err != nil {
					t.Fatal(err)
				}
				if scenario == "revoked" {
					return
				}
				userID, kind, expiry := admin.ID, "browser", time.Now().Add(time.Hour)
				switch scenario {
				case "expired":
					expiry = time.Now().Add(-time.Minute)
				case "changed to cli":
					kind = "cli"
				case "changed user":
					user, err := h.store.CreateUser(ctx, "Other Local User", "other-local@example.test", "hash", core.RoleUser)
					if err != nil {
						t.Fatal(err)
					}
					userID = user.ID
				}
				if err := h.store.CreateSession(ctx, originalHash, userID, kind, expiry); err != nil {
					t.Fatal(err)
				}
			}
			assertSSOFailure(t, h.complete(flow, h.admin), "/account", "denied")
			if h.provider.exchanges != 1 || h.provider.keys != 1 {
				t.Fatalf("test did not reach signed identity resolution: exchanges=%d keys=%d", h.provider.exchanges, h.provider.keys)
			}
			linked, err := h.store.HasSSOIdentity(ctx, admin.ID)
			if err != nil || linked {
				t.Fatalf("invalidated browser persisted identity: linked=%v err=%v", linked, err)
			}
			after, err := h.store.UserByID(ctx, admin.ID)
			if err != nil || after.DisplayName != admin.DisplayName || after.Email != admin.Email {
				t.Fatalf("invalidated browser changed account: %+v %v", after, err)
			}
			sessions, err := h.store.ListSessions(ctx, admin.ID, originalHash)
			if err != nil {
				t.Fatal(err)
			}
			for _, session := range sessions {
				if session.ID != originalHash {
					t.Fatal("invalidated browser issued a new session")
				}
			}
			audit, err := h.store.ListAudit(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range audit {
				if event.Action == "user.sso_linked" {
					t.Fatal("invalidated browser recorded successful link")
				}
			}
			assertSSOFailure(t, h.complete(flow, h.admin), "/account", "expired")
		})
	}
}

func TestSafeSSOReturnTo(t *testing.T) {
	for _, unsafe := range []string{"", "relative", "https://evil.test", "//evil.test", "///evil.test", "/\\evil", "/%5cevil", "/%2f%2fevil", "/%0d%0aLocation:evil", "/%00evil", "/api/v1/admin/sso", "/%61pi/v1/me", "/login", "%", "/" + strings.Repeat("a", 2048)} {
		if got := safeSSOReturnTo(unsafe); got != "/" {
			t.Errorf("unsafe return %q -> %q", unsafe, got)
		}
	}
	for raw, want := range map[string]string{"/": "/", "/projects/123?view=board#issue": "/projects/123?view=board#issue", "/projects/1/issues/2#comment-9f0c-2b_A": "/projects/1/issues/2#comment-9f0c-2b_A", "/projects/1#a%20b": "/projects/1", "/projects/1#%3Cscript%3E": "/projects/1", "/projects/1#x/y": "/projects/1", "/auth/device?userCode=ABC": "/auth/device?userCode=ABC", "/projects?next=https%3A%2F%2Fevil.test": "/projects?next=https%3A%2F%2Fevil.test"} {
		if got := safeSSOReturnTo(raw); got != want {
			t.Errorf("return %q=%q want=%q", raw, got, want)
		}
	}
	h := newSSOHarness(t)
	h.enable()
	r := h.complete(h.start("https://evil.test"), nil)
	assertSSOStatus(t, r, 302)
	if r.Header().Get("Location") != "/" {
		t.Fatalf("open redirect: %v", r.Header())
	}
}

func TestSSOProviderFailuresAndSignedClaimValidation(t *testing.T) {
	tests := []struct {
		name, reason string
		change       func(*signedSSOProvider)
	}{
		{"exchange", "identity", func(p *signedSSOProvider) { p.exchangeFailure = true }},
		{"missing ID token", "identity", func(p *signedSSOProvider) { p.missingToken = true }},
		{"forged signature", "identity", func(p *signedSSOProvider) { p.badSignature = true }},
		{"unavailable keys", "identity", func(p *signedSSOProvider) { p.keysFailure = true }},
	}
	for name, value := range map[string]any{"iss": "https://evil.test", "aud": "wrong-client", "tid": "other-tenant", "nonce": "wrong-nonce", "sub": "", "exp": time.Now().Add(-time.Hour).Unix(), "nbf": time.Now().Add(time.Hour).Unix()} {
		key, val := name, value
		tests = append(tests, struct {
			name, reason string
			change       func(*signedSSOProvider)
		}{key, "identity", func(p *signedSSOProvider) { p.claims = func(c map[string]any) { c[key] = val } }})
	}
	tests = append(tests, struct {
		name, reason string
		change       func(*signedSSOProvider)
	}{"missing profile", "profile", func(p *signedSSOProvider) { p.claims = func(c map[string]any) { delete(c, "email") } }})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			tc.change(h.provider)
			assertSSOFailure(t, h.complete(h.start("/"), nil), "/login", tc.reason)
			users, _ := h.store.ListUsers(context.Background())
			if len(users) != 1 {
				t.Fatal("invalid identity created local user")
			}
			assertSSORedacted(t, h.logs.String())
		})
	}
}

func TestSSOCallbackStateCookieCodeAndProviderError(t *testing.T) {
	for _, scenario := range []string{"no cookie", "wrong cookie", "short", "long", "unknown", "denied", "no code", "oversize code", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			flow := h.start("/")
			u, _ := url.Parse(flow.callback)
			q := u.Query()
			reason := "expired"
			switch scenario {
			case "no cookie":
				flow.state = nil
			case "wrong cookie":
				flow.state = &http.Cookie{Name: ssoCookie, Value: "mismatch"}
			case "short", "long", "unknown":
				n := map[string]int{"short": 31, "long": 129, "unknown": 40}[scenario]
				state := strings.Repeat("s", n)
				q.Set("state", state)
				flow.state = &http.Cookie{Name: ssoCookie, Value: state}
			case "denied":
				q.Set("error", "provider-error-do-not-disclose")
				q.Set("error_description", ssoTestSecret)
				reason = "denied"
			case "no code":
				q.Del("code")
			case "oversize code":
				q.Set("code", strings.Repeat("c", 16385))
			case "expired":
				stored, err := h.store.ConsumeSSOFlow(context.Background(), appauth.HashToken(flow.state.Value))
				if err != nil {
					t.Fatal(err)
				}
				stored.StateHash = appauth.HashToken(flow.state.Value)
				stored.ExpiresAt = time.Now().Add(-time.Minute)
				if err := h.store.CreateSSOFlow(context.Background(), stored); err != nil {
					t.Fatal(err)
				}
			}
			u.RawQuery = q.Encode()
			flow.callback = u.String()
			r := h.complete(flow, nil)
			assertSSOFailure(t, r, "/login", reason)
			if c := ssoResponseCookie(t, r, ssoCookie); c.MaxAge != -1 {
				t.Fatal("failure retained state cookie")
			}
			if h.provider.exchanges != 0 {
				t.Fatal("invalid callback reached token endpoint")
			}
			if scenario == "denied" || scenario == "no code" || scenario == "oversize code" {
				q.Del("error")
				q.Set("code", "valid-again")
				u.RawQuery = q.Encode()
				flow.callback = u.String()
				assertSSOFailure(t, h.complete(flow, nil), "/login", "expired")
			}
			assertSSORedacted(t, h.logs.String())
		})
	}
}
