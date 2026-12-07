package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

const githubTestClient = "Iv1.fixture"

type githubProvider struct {
	t         *testing.T
	origin    string
	api       string
	challenge string
	profile   string
	emails    string
	token     string
	status    int
	exchanges int
	requests  []string
}

func (p *githubProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	p.requests = append(p.requests, r.URL.String())
	if r.URL.Scheme != "https" {
		return nil, errors.New("insecure provider endpoint")
	}
	if r.URL.String() == p.origin+"/login/oauth/access_token" {
		p.exchanges++
		if r.ParseForm() != nil || r.Method != http.MethodPost || r.Form.Get("client_id") != githubTestClient || r.Form.Get("client_secret") != ssoTestSecret || r.Form.Get("code") != "valid-code" || r.Form.Get("redirect_uri") != ssoTestOrigin+githubCallback || r.Form.Get("grant_type") != "authorization_code" {
			p.t.Errorf("invalid GitHub code exchange: %v", r.Form)
		}
		challenge := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(challenge[:]) != p.challenge {
			p.t.Error("GitHub PKCE verifier did not match authorization challenge")
		}
		body := p.token
		if body == "" {
			body = `{"access_token":"test-token-not-stored","token_type":"bearer"}`
		}
		status := p.status
		if status == 0 {
			status = 200
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	body := p.profile
	if r.URL.String() == p.api+"/user" {
		if body == "" {
			body = `{"id":42,"login":"octocat","name":"Octo Cat"}`
		}
	} else if r.URL.String() == p.api+"/user/emails" {
		body = p.emails
		if body == "" {
			body = `[{"email":"octo@example.test","primary":true,"verified":true}]`
		}
	} else {
		return nil, errors.New("unexpected GitHub endpoint")
	}
	if r.Header.Get("Authorization") != "Bearer test-token-not-stored" {
		p.t.Error("GitHub profile request had no bearer token")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func githubHarness(t *testing.T) (*ssoHarness, *githubProvider) {
	t.Helper()
	h := newSSOHarness(t)
	p := &githubProvider{t: t, origin: "https://github.com", api: "https://api.github.com"}
	h.options.SSOHTTPClient = &http.Client{Transport: p, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	h.app = New(h.store, h.options)
	return h, p
}

func githubStart(t *testing.T, h *ssoHarness, p *githubProvider, link bool) (string, *http.Cookie) {
	t.Helper()
	var r *httptest.ResponseRecorder
	if link {
		r = ssoRequest(t, h.app, http.MethodPost, "/api/v1/account/github/link", map[string]string{"password": ssoTestPassword}, h.admin)
	} else {
		r = ssoRequest(t, h.app, http.MethodGet, "/api/v1/auth/github/start?returnTo=%2Fprojects", nil)
	}
	if link {
		assertSSOStatus(t, r, 200)
	} else {
		assertSSOStatus(t, r, 302)
	}
	location := r.Header().Get("Location")
	if link {
		var result struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		location = result.URL
	}
	u, err := url.Parse(location)
	if err != nil || u.Scheme+"://"+u.Host != p.origin || u.Path != "/login/oauth/authorize" || u.Query().Get("client_id") != githubTestClient || u.Query().Get("redirect_uri") != ssoTestOrigin+githubCallback || u.Query().Get("scope") != "read:user user:email" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("response_type") != "code" || len(u.Query().Get("state")) < 32 {
		t.Fatalf("GitHub authorization: %s, err=%v", location, err)
	}
	p.challenge = u.Query().Get("code_challenge")
	return u.Query().Get("state"), ssoResponseCookie(t, r, githubCookie)
}

func githubComplete(t *testing.T, h *ssoHarness, state string, stateCookie *http.Cookie, extra ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	cookies := append([]*http.Cookie{stateCookie}, extra...)
	return ssoRequest(t, h.app, http.MethodGet, "/api/v1/auth/github/callback?code=valid-code&state="+url.QueryEscape(state), nil, cookies...)
}

func TestGitHubSSOConfigurationSignInLinkAndEnterprise(t *testing.T) {
	h, p := githubHarness(t)
	ctx := context.Background()
	r := ssoRequest(t, h.app, "GET", "/api/v1/admin/github-sso", nil, h.admin)
	assertSSOStatus(t, r, 200)
	if !strings.Contains(r.Body.String(), `"mode":"public"`) || !strings.Contains(r.Body.String(), `"secretConfigured":false`) || !strings.Contains(r.Body.String(), githubCallback) {
		t.Fatalf("GitHub default: %s", r.Body)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/admin/github-sso", nil), 401)
	assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", `{}`, h.admin), 400)
	config := map[string]any{"enabled": true, "mode": "public", "clientId": githubTestClient, "clientSecret": ssoTestSecret}
	r = ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", config, h.admin)
	assertSSOStatus(t, r, 200)
	if strings.Contains(r.Body.String(), ssoTestSecret) || !strings.Contains(r.Body.String(), `"secretAvailable":true`) {
		t.Fatalf("GitHub secret leaked or unavailable: %s", r.Body)
	}
	cfg, err := h.store.GitHubConfiguration(ctx)
	if err != nil || cfg.Revision == "" || cfg.ClientID != githubTestClient || strings.Contains(string(cfg.Secret), ssoTestSecret) {
		t.Fatalf("stored GitHub config: %+v %v", cfg, err)
	}
	r = ssoRequest(t, h.app, "GET", "/api/v1/auth/sso", nil)
	if !strings.Contains(r.Body.String(), `"githubEnabled":true`) || strings.Contains(r.Body.String(), ssoTestSecret) {
		t.Fatalf("public provider status: %s", r.Body)
	}
	state, cookie := githubStart(t, h, p, false)
	r = githubComplete(t, h, state, cookie)
	assertSSOStatus(t, r, 302)
	if r.Header().Get("Location") != "/projects" || p.exchanges != 1 {
		t.Fatalf("GitHub sign-in result: %v, exchanges=%d", r.Header(), p.exchanges)
	}
	loggedIn := ssoResponseCookie(t, r, sessionCookie)
	user, err := h.store.SessionUser(ctx, appauth.HashToken(loggedIn.Value))
	if err != nil || user.Role != core.RoleUser || user.Email != "octo@example.test" {
		t.Fatalf("GitHub user: %+v %v", user, err)
	}
	if linked, err := h.store.HasSSOIdentity(ctx, user.ID); err != nil || linked {
		t.Fatalf("GitHub linked to Microsoft: %v %v", linked, err)
	}
	r = ssoRequest(t, h.app, "GET", "/api/v1/account/sso", nil, loggedIn)
	if !strings.Contains(r.Body.String(), `"githubLinked":true`) || !strings.Contains(r.Body.String(), `"passwordLogin":false`) {
		t.Fatalf("GitHub account status: %s", r.Body)
	}
	r = githubComplete(t, h, state, cookie)
	assertSSOStatus(t, r, 303)
	if r.Header().Get("Location") != "/login?githubError=expired" {
		t.Fatalf("replayed GitHub callback: %s", r.Header().Get("Location"))
	}
	r = ssoRequest(t, h.app, "GET", "/api/v1/auth/github/callback?state=invalid", nil, h.admin)
	assertSSOStatus(t, r, 303)
	if r.Header().Get("Location") != "/account?githubError=expired" {
		t.Fatalf("administrator callback error: %s", r.Header().Get("Location"))
	}
	p.emails = `[{"email":"unverified@example.test","primary":true,"verified":false}]`
	state, cookie = githubStart(t, h, p, false)
	r = githubComplete(t, h, state, cookie)
	assertSSOStatus(t, r, 303)
	if r.Header().Get("Location") != "/login?githubError=profile" {
		t.Fatalf("unverified GitHub email: %s", r.Header().Get("Location"))
	}
	p.emails = `[{"email":"admin@example.test","primary":true,"verified":true}]`
	p.profile = `{"id":77,"login":"admin-gh","name":"GitHub Administrator"}`
	state, cookie = githubStart(t, h, p, false)
	r = githubComplete(t, h, state, cookie)
	assertSSOStatus(t, r, 303)
	if r.Header().Get("Location") != "/login?githubError=conflict" {
		t.Fatalf("email auto-linked: %s", r.Header().Get("Location"))
	}
	state, cookie = githubStart(t, h, p, true)
	r = githubComplete(t, h, state, cookie, h.admin)
	assertSSOStatus(t, r, 302)
	if r.Header().Get("Location") != "/account" {
		t.Fatalf("GitHub link redirect: %s", r.Header().Get("Location"))
	}
	admin, _ := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
	if linked, err := h.store.HasGitHubIdentity(ctx, admin.ID); err != nil || !linked {
		t.Fatalf("explicit GitHub link: %v %v", linked, err)
	}
	config = map[string]any{"enabled": true, "mode": "enterprise", "enterpriseUrl": "https://ghe.example.test/", "clientId": githubTestClient}
	assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", config, h.admin), 400)
	config["clientSecret"] = ssoTestSecret
	assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/github-sso", config, h.admin), 200)
	p.origin, p.api = "https://ghe.example.test", "https://ghe.example.test/api/v3"
	p.profile = ""
	p.emails = `[{"email":"enterprise@example.test","primary":true,"verified":true}]`
	state, cookie = githubStart(t, h, p, false)
	r = githubComplete(t, h, state, cookie)
	assertSSOStatus(t, r, 302)
	enterpriseUser, _ := h.store.SessionUser(ctx, appauth.HashToken(ssoResponseCookie(t, r, sessionCookie).Value))
	if enterpriseUser.ID == user.ID || enterpriseUser.ID == admin.ID || enterpriseUser.Email != "enterprise@example.test" {
		t.Fatalf("Enterprise identity crossed instance boundary: %+v", enterpriseUser)
	}
}
