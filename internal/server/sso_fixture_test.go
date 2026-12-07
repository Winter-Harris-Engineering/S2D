package server

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"s2d/internal/store/sqlite"
)

const (
	ssoTestTenant   = "abcdefab-1234-4234-8234-abcdefabcdef"
	ssoTestClient   = "22222222-2222-4222-8222-222222222222"
	ssoTestOrigin   = "https://s2d.example.test"
	ssoTestSecret   = "provider-client-secret-do-not-disclose"
	ssoTestPassword = "correct horse battery staple"
)

// This transport serves discovery, authorization, token exchange and JWKS for
// the real Entra issuer. Production still performs coreos signature and claim
// verification; neither the issuer nor the verifier is replaced by a test hook.
type signedSSOProvider struct {
	t                                                            *testing.T
	key                                                          *rsa.PrivateKey
	codes                                                        map[string]url.Values
	secret                                                       string
	claims                                                       func(map[string]any)
	discoveryFailure, exchangeFailure, keysFailure, badSignature bool
	missingToken                                                 bool
	exchanges, discoveries, keys                                 int
	lastVerifier                                                 string
	beforeToken                                                  func()
}

func newSignedSSOProvider(t *testing.T) *signedSSOProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &signedSSOProvider{t: t, key: key, codes: map[string]url.Values{}, secret: ssoTestSecret}
}

func (p *signedSSOProvider) response(r *http.Request, status int, body any) *http.Response {
	encoded, err := json.Marshal(body)
	if err != nil {
		p.t.Fatal(err)
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(encoded)), Request: r}
}

func (p *signedSSOProvider) RoundTrip(r *http.Request) (*http.Response, error) {
	issuer := "https://" + r.URL.Host + "/" + ssoTestTenant + "/v2.0"
	if r.URL.Scheme != "https" || (r.URL.Host != "login.microsoftonline.com" && r.URL.Host != "login.microsoftonline.us" && r.URL.Host != "login.partner.microsoftonline.cn") {
		p.t.Errorf("unexpected provider destination: %s", r.URL)
		return nil, fmt.Errorf("unexpected provider destination")
	}
	switch r.URL.String() {
	case issuer + "/.well-known/openid-configuration":
		p.discoveries++
		if p.discoveryFailure {
			return p.response(r, 503, map[string]string{"error": ssoTestSecret}), nil
		}
		return p.response(r, 200, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}, "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}}), nil
	case issuer + "/keys":
		p.keys++
		if p.keysFailure {
			return p.response(r, 503, map[string]string{"error": ssoTestSecret}), nil
		}
		return p.response(r, 200, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "server-fixture", "n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes())}}}), nil
	case issuer + "/token":
		p.exchanges++
		if err := r.ParseForm(); err != nil {
			p.t.Fatal(err)
		}
		grant, ok := p.codes[r.Form.Get("code")]
		delete(p.codes, r.Form.Get("code"))
		verifier := r.Form.Get("code_verifier")
		p.lastVerifier = verifier
		challenge := sha256.Sum256([]byte(verifier))
		valid := ok && r.Method == http.MethodPost && r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("client_id") == ssoTestClient && r.Form.Get("client_secret") == p.secret && r.Form.Get("redirect_uri") == ssoTestOrigin+ssoCallback && len(verifier) >= 43 && len(verifier) <= 128 && base64.RawURLEncoding.EncodeToString(challenge[:]) == grant.Get("code_challenge")
		if !valid || p.exchangeFailure {
			return p.response(r, 400, map[string]string{"error": "invalid_grant", "error_description": ssoTestSecret}), nil
		}
		if p.beforeToken != nil {
			p.beforeToken()
		}
		claims := map[string]any{"iss": issuer, "sub": "provider-subject", "aud": ssoTestClient, "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nbf": time.Now().Add(-time.Minute).Unix(), "nonce": grant.Get("nonce"), "tid": ssoTestTenant, "name": "Microsoft Person", "email": "person@example.test"}
		if p.claims != nil {
			p.claims(claims)
		}
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"server-fixture","typ":"JWT"}`))
		payload, err := json.Marshal(claims)
		if err != nil {
			p.t.Fatal(err)
		}
		input := header + "." + base64.RawURLEncoding.EncodeToString(payload)
		digest := sha256.Sum256([]byte(input))
		signature, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
		if err != nil {
			p.t.Fatal(err)
		}
		if p.badSignature {
			signature[0] ^= 1
		}
		tokens := map[string]any{"access_token": "access-token-do-not-disclose", "refresh_token": "refresh-token-do-not-disclose", "token_type": "Bearer", "expires_in": 3600}
		if !p.missingToken {
			tokens["id_token"] = input + "." + base64.RawURLEncoding.EncodeToString(signature)
		}
		return p.response(r, 200, tokens), nil
	}
	if r.URL.Scheme+"://"+r.URL.Host+r.URL.Path == issuer+"/authorize" {
		q := r.URL.Query()
		nonce, nonceErr := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(q.Get("nonce"))
		if r.Method != http.MethodGet || q.Get("client_id") != ssoTestClient || q.Get("redirect_uri") != ssoTestOrigin+ssoCallback || q.Get("response_type") != "code" || q.Get("scope") != "openid profile email" || q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || nonceErr != nil || len(nonce) < 16 || len(q.Get("state")) < 32 || q.Get("response_mode") != "query" || q.Get("prompt") != "select_account" || q.Get("client_secret") != "" {
			p.t.Fatalf("unsafe authorization parameters: %v", q)
		}
		code := fmt.Sprintf("authorization-code-%d", len(p.codes)+p.exchanges)
		p.codes[code] = q
		response := p.response(r, 302, nil)
		response.Header.Set("Location", ssoTestOrigin+ssoCallback+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode())
		return response, nil
	}
	p.t.Errorf("unexpected provider path: %s", r.URL)
	return nil, fmt.Errorf("unexpected provider path")
}

type ssoHarness struct {
	t        *testing.T
	store    *sqlite.Store
	app      http.Handler
	provider *signedSSOProvider
	options  Options
	admin    *http.Cookie
	logs     bytes.Buffer
}

func newSSOHarness(t *testing.T) *ssoHarness {
	t.Helper()
	h := &ssoHarness{t: t, store: testSQLiteStore(t), provider: newSignedSSOProvider(t)}
	h.options = Options{PublicURL: ssoTestOrigin, SecureCookies: true, SetupToken: testSetupToken, SSOKeyPath: filepath.Join(t.TempDir(), "sso.key"), SSOHTTPClient: &http.Client{Transport: h.provider, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, Logger: slog.New(slog.NewTextHandler(&h.logs, nil))}
	h.app = New(h.store, h.options)
	r := ssoRequest(t, h.app, "POST", "/api/v1/setup", map[string]string{"setupToken": testSetupToken, "displayName": "Local Administrator", "email": "admin@example.test", "password": ssoTestPassword})
	assertSSOStatus(t, r, 201)
	h.admin = ssoResponseCookie(t, r, sessionCookie)
	return h
}

func ssoRequest(t *testing.T, app http.Handler, method, target string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if value, ok := body.(string); ok {
		raw = []byte(value)
	} else if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, target, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	if method != "GET" {
		r.Header.Set("Origin", ssoTestOrigin)
	}
	for _, cookie := range cookies {
		if cookie != nil {
			r.AddCookie(cookie)
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func ssoResponseCookie(t *testing.T, r *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range r.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("missing cookie %s: %v", name, r.Header())
	return nil
}

func assertSSOStatus(t *testing.T, r *httptest.ResponseRecorder, expected int) {
	t.Helper()
	if r.Code != expected {
		t.Fatalf("status=%d, want=%d body=%s location=%s", r.Code, expected, r.Body, r.Header().Get("Location"))
	}
}

func (h *ssoHarness) configure(enabled bool, secret string) *httptest.ResponseRecorder {
	h.t.Helper()
	return ssoRequest(h.t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"enabled": enabled, "tenantId": ssoTestTenant, "clientId": ssoTestClient, "clientSecret": secret}, h.admin)
}

func (h *ssoHarness) enable() {
	h.t.Helper()
	assertSSOStatus(h.t, h.configure(true, ssoTestSecret), 200)
}

type ssoBrowserFlow struct {
	state    *http.Cookie
	callback string
}

func (h *ssoHarness) authorize(r *httptest.ResponseRecorder, link bool) ssoBrowserFlow {
	h.t.Helper()
	location := r.Header().Get("Location")
	if link {
		assertSSOStatus(h.t, r, 200)
		var body struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
			h.t.Fatal(err)
		}
		location = body.URL
	} else {
		assertSSOStatus(h.t, r, 302)
	}
	state := ssoResponseCookie(h.t, r, ssoCookie)
	if !state.HttpOnly || !state.Secure || state.SameSite != http.SameSiteLaxMode || state.Path != "/api/v1/auth/entra" || state.MaxAge != 600 || state.Domain != "" || r.Header().Get("Cache-Control") != "no-store" {
		h.t.Fatalf("unsafe flow cookie: %+v headers=%v", state, r.Header())
	}
	response, err := h.options.SSOHTTPClient.Get(location)
	if err != nil {
		h.t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 302 {
		h.t.Fatalf("provider authorization status=%d", response.StatusCode)
	}
	callback := response.Header.Get("Location")
	u, err := url.Parse(callback)
	if err != nil || u.Query().Get("state") != state.Value {
		h.t.Fatalf("state mismatch: %s", callback)
	}
	return ssoBrowserFlow{state: state, callback: callback}
}

func (h *ssoHarness) start(returnTo string) ssoBrowserFlow {
	h.t.Helper()
	return h.authorize(ssoRequest(h.t, h.app, "GET", "/api/v1/auth/entra/start?returnTo="+url.QueryEscape(returnTo), nil), false)
}

func (h *ssoHarness) complete(flow ssoBrowserFlow, session *http.Cookie) *httptest.ResponseRecorder {
	h.t.Helper()
	return ssoRequest(h.t, h.app, "GET", flow.callback, nil, flow.state, session)
}

func assertSSOFailure(t *testing.T, r *httptest.ResponseRecorder, target, reason string) {
	t.Helper()
	assertSSOStatus(t, r, 303)
	if r.Header().Get("Location") != target+"?ssoError="+reason || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unsafe failure response: %v %s", r.Header(), r.Body)
	}
	for _, cookie := range r.Result().Cookies() {
		if cookie.Name == sessionCookie {
			t.Fatal("failed SSO issued a session")
		}
	}
	assertSSORedacted(t, r.Header().Get("Location")+r.Body.String())
}

func assertSSORedacted(t *testing.T, value string) {
	t.Helper()
	for _, secret := range []string{ssoTestSecret, "access-token-do-not-disclose", "refresh-token-do-not-disclose", "provider-error-do-not-disclose"} {
		if strings.Contains(value, secret) {
			t.Fatalf("SSO response/log exposed secret: %s", value)
		}
	}
}
