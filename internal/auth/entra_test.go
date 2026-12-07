package auth

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"s2d/internal/core"
)

const (
	entraTestTenant   = "11111111-2222-3333-4444-555555555555"
	entraTestClientID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	entraTestSecret   = "client-secret+&=DO-NOT-EXPOSE"
	entraTestRedirect = "https://s2d.example.test/api/v1/auth/microsoft/callback"
	entraTestCode     = "authorization-code-DO-NOT-EXPOSE"
	entraTestNonce    = "nonce-DO-NOT-EXPOSE"
	// RFC 7636 appendix B's independent S256 test vector.
	entraTestVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	entraTestChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

type entraTransportFunc func(*http.Request) (*http.Response, error)

func (fn entraTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// This provider serves real discovery, JWKS, authorization, and token endpoints.
// Only transport routing changes: production issuer and signature checks run intact.
// Every request is confined to the local TLS server; no Microsoft access is needed.
type entraProviderFixture struct {
	cloud           core.AzureCloud
	key             *rsa.PrivateKey
	issuer          string
	now             time.Time
	http            *http.Client
	mu              sync.Mutex
	body            map[string]any
	status          int
	form            url.Values
	counts          map[string]int
	discoveryStatus int
	discoveryBody   any
	jwksStatus      int
}

func newEntraProviderFixture(t *testing.T, clouds ...core.AzureCloud) *entraProviderFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &entraProviderFixture{
		key: key, issuer: "https://login.microsoftonline.com/" + entraTestTenant + "/v2.0",
		now: time.Unix(2000000000, 0), status: http.StatusOK, counts: map[string]int{},
		discoveryStatus: http.StatusOK, jwksStatus: http.StatusOK,
	}
	if len(clouds) > 0 {
		f.cloud = clouds[0]
	}
	f.issuer, err = EntraIssuer(f.cloud, entraTestTenant)
	if err != nil {
		t.Fatal(err)
	}
	f.discoveryBody = map[string]any{
		"issuer": f.issuer, "authorization_endpoint": f.issuer + "/authorize",
		"token_endpoint": f.issuer + "/token", "jwks_uri": f.issuer + "/keys",
		// Advertising other algorithms must not override the client's RS256 policy.
		"id_token_signing_alg_values_supported": []string{"RS256", "RS512", "HS256", "none"},
	}
	originalNow := entraNow
	entraNow = func() time.Time { return f.now }
	t.Cleanup(func() { entraNow = originalNow })
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.counts[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/" + entraTestTenant + "/v2.0/.well-known/openid-configuration":
			w.WriteHeader(f.discoveryStatus)
			json.NewEncoder(w).Encode(f.discoveryBody)
		case "/" + entraTestTenant + "/v2.0/keys":
			w.WriteHeader(f.jwksStatus)
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{
				"kty": "RSA", "kid": "fixture-key", "use": "sig", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()), "e": "AQAB",
			}}})
		case "/" + entraTestTenant + "/v2.0/authorize":
			q := r.URL.Query()
			for name, want := range map[string]string{
				"client_id": entraTestClientID, "redirect_uri": entraTestRedirect, "response_type": "code",
				"scope": "openid profile email", "state": "browser-state", "nonce": entraTestNonce,
				"code_challenge": entraTestChallenge, "code_challenge_method": "S256",
			} {
				if q.Get(name) != want {
					t.Errorf("authorization %s = %q; want %q", name, q.Get(name), want)
					http.Error(w, "bad authorization request", http.StatusBadRequest)
					return
				}
			}
			http.Redirect(w, r, entraTestRedirect+"?code="+entraTestCode+"&state="+q.Get("state"), http.StatusFound)
		case "/" + entraTestTenant + "/v2.0/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			f.form = r.PostForm
			if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
				t.Errorf("exchange must POST credentials in form only: %s %s", r.Method, r.URL.Path)
			}
			challenge := sha256.Sum256([]byte(f.form.Get("code_verifier")))
			if f.form.Get("client_id") != entraTestClientID || f.form.Get("client_secret") != entraTestSecret ||
				f.form.Get("redirect_uri") != entraTestRedirect || f.form.Get("grant_type") != "authorization_code" ||
				f.form.Get("code") != entraTestCode || base64.RawURLEncoding.EncodeToString(challenge[:]) != entraTestChallenge {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": entraTestSecret + entraTestCode + entraTestVerifier})
				return
			}
			w.WriteHeader(f.status)
			json.NewEncoder(w).Encode(f.body)
		default:
			t.Errorf("unexpected provider path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := server.Client().Transport
	f.http = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}, Transport: entraTransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || !strings.HasPrefix(f.issuer, "https://"+r.URL.Host+"/") {
			return nil, fmt.Errorf("unexpected outbound provider URL: %s", r.URL)
		}
		local := r.Clone(r.Context())
		local.URL.Scheme, local.URL.Host, local.Host = target.Scheme, target.Host, target.Host
		return transport.RoundTrip(local)
	})}
	return f
}

func (f *entraProviderFixture) client(t *testing.T) *EntraClient {
	t.Helper()
	client, err := NewEntraClient(context.Background(), core.SSOConfiguration{Cloud: f.cloud, TenantID: entraTestTenant, ClientID: entraTestClientID}, entraTestSecret, entraTestRedirect, f.http)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func (f *entraProviderFixture) claims() map[string]any {
	return map[string]any{
		"iss": f.issuer, "aud": entraTestClientID, "sub": "immutable-subject", "tid": entraTestTenant,
		"iat": f.now.Add(-time.Minute).Unix(), "exp": f.now.Add(time.Hour).Unix(), "nbf": f.now.Add(-time.Minute).Unix(),
		"nonce": entraTestNonce, "name": "  Ada Lovelace  ", "email": "  ADA@EXAMPLE.TEST  ",
		// These must never become the application's identity or credentials.
		"oid": "different-object-id", "preferred_username": "different@example.test", "roles": []string{"admin"},
	}
}

func signEntraClaims(t *testing.T, key *rsa.PrivateKey, claims map[string]any, alg string) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": alg, "kid": "fixture-key", "typ": "JWT"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	var sig []byte
	switch alg {
	case "HS256":
		// A classic algorithm-confusion attempt: sign with public RSA key bytes.
		mac := hmac.New(sha256.New, x509.MarshalPKCS1PublicKey(&key.PublicKey))
		mac.Write([]byte(input))
		sig = mac.Sum(nil)
	case "RS512":
		hash := sha512.Sum512([]byte(input))
		sig, err = rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA512, hash[:])
	default:
		hash := sha256.Sum256([]byte(input))
		sig, err = rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	}
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (f *entraProviderFixture) respond(raw any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = http.StatusOK
	f.body = map[string]any{"access_token": "access-DO-NOT-EXPOSE", "refresh_token": "refresh-DO-NOT-EXPOSE", "token_type": "Bearer", "id_token": raw}
}

func assertEntraFailure(t *testing.T, identity core.SSOIdentity, err error, want string) {
	t.Helper()
	if identity != (core.SSOIdentity{}) || err == nil || err.Error() != want {
		t.Fatalf("identity/error = %#v, %v; want empty identity and %q", identity, err, want)
	}
	if errors.Unwrap(err) != nil {
		t.Fatal("public auth error retains underlying provider details")
	}
}

func TestEntraAuthorizationAndPKCEExchange(t *testing.T) {
	f := newEntraProviderFixture(t)
	client := f.client(t)
	if got, _ := EntraIssuer(core.AzurePublic, entraTestTenant); got != f.issuer {
		t.Fatalf("issuer = %q", got)
	}
	if client.OAuth.Endpoint.AuthStyle != oauth2.AuthStyleInParams || !reflect.DeepEqual(client.OAuth.Scopes, []string{"openid", "profile", "email"}) {
		t.Fatalf("unexpected OAuth configuration: auth style %v, scopes %v", client.OAuth.Endpoint.AuthStyle, client.OAuth.Scopes)
	}
	f.respond(signEntraClaims(t, f.key, f.claims(), "RS256"))
	authorization := client.OAuth.AuthCodeURL("browser-state", oidc.Nonce(entraTestNonce), oauth2.S256ChallengeOption(entraTestVerifier))
	if strings.Contains(authorization, entraTestSecret) || strings.Contains(authorization, entraTestVerifier) {
		t.Fatal("authorization URL exposes a secret or PKCE verifier")
	}
	response, err := f.http.Get(authorization)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	callback, err := response.Location()
	if err != nil || response.StatusCode != http.StatusFound || callback.Query().Get("state") != "browser-state" {
		t.Fatalf("authorization response = %v, %v", response, err)
	}
	identity, err := client.Authenticate(context.Background(), f.http, callback.Query().Get("code"), entraTestVerifier, entraTestNonce)
	want := core.SSOIdentity{Issuer: f.issuer, Subject: "immutable-subject", Name: "Ada Lovelace", Email: "ada@example.test"}
	if err != nil || identity != want {
		t.Fatalf("identity = %#v, %v; want %#v", identity, err, want)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.form.Get("code_verifier") != entraTestVerifier || f.counts["/"+entraTestTenant+"/v2.0/keys"] != 1 {
		t.Fatal("exchange did not use PKCE and the discovered RSA public key")
	}
}

func TestEntraSignedIdentityClaims(t *testing.T) {
	f := newEntraProviderFixture(t)
	client := f.client(t)
	const invalid = "Microsoft identity token validation failed"
	const mismatch = "Microsoft identity does not match this sign-in"
	const badClaims = "invalid Microsoft identity claims"
	cases := []struct {
		name, claim string
		value       any
		want        string
	}{
		{"wrong issuer", "iss", "https://attacker.example.test", invalid},
		{"missing issuer", "iss", nil, invalid},
		{"wrong audience", "aud", "another-client", invalid},
		{"missing audience", "aud", nil, invalid},
		{"audience array excludes client", "aud", []string{"other", "different"}, invalid},
		{"expired", "exp", f.now.Add(-time.Second).Unix(), invalid},
		{"expiry boundary", "exp", f.now.Unix(), invalid},
		{"missing expiry", "exp", nil, invalid},
		{"malformed expiry", "exp", "not-a-number", invalid},
		{"wrong nonce", "nonce", "wrong-nonce", mismatch},
		{"missing nonce", "nonce", nil, mismatch},
		{"empty nonce", "nonce", "", mismatch},
		{"wrong tenant", "tid", "another-tenant", mismatch},
		{"missing tenant", "tid", nil, mismatch},
		{"malformed tenant", "tid", 123, badClaims},
		{"empty subject", "sub", "", mismatch},
		{"missing subject", "sub", nil, mismatch},
		{"blank subject", "sub", " \t ", mismatch},
		{"oversized subject", "sub", strings.Repeat("s", 256), mismatch},
		{"nbf outside one minute", "nbf", f.now.Add(time.Minute + time.Second).Unix(), mismatch},
		{"nbf outside library leeway", "nbf", f.now.Add(6 * time.Minute).Unix(), invalid},
		{"malformed nbf", "nbf", "not-a-number", invalid},
		{"fractional nbf", "nbf", float64(f.now.Unix()) + .5, badClaims},
		{"missing name", "name", nil, ErrSSOProfile.Error()},
		{"blank name", "name", " \t ", ErrSSOProfile.Error()},
		{"short name", "name", "A", ErrSSOProfile.Error()},
		{"long name", "name", strings.Repeat("n", 121), ErrSSOProfile.Error()},
		{"malformed name", "name", []string{"Ada"}, badClaims},
		{"missing email no username fallback", "email", nil, ErrSSOProfile.Error()},
		{"blank email", "email", " \t ", ErrSSOProfile.Error()},
		{"invalid email", "email", "not-an-email", ErrSSOProfile.Error()},
		{"display name email", "email", "Ada <ada@example.test>", ErrSSOProfile.Error()},
		{"multiple emails", "email", "ada@example.test,eve@example.test", ErrSSOProfile.Error()},
		{"email newline", "email", "ada@example.test\nBcc: eve@example.test", ErrSSOProfile.Error()},
		{"long email", "email", strings.Repeat("a", 64) + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 62), ErrSSOProfile.Error()},
		{"malformed email", "email", true, badClaims},
		{"wrong authorized party", "azp", "another-client", mismatch},
		{"multiple audiences without authorized party", "aud", []string{entraTestClientID, "other"}, mismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := f.claims()
			if tc.value == nil {
				delete(claims, tc.claim)
			} else {
				claims[tc.claim] = tc.value
			}
			f.respond(signEntraClaims(t, f.key, claims, "RS256"))
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
			assertEntraFailure(t, identity, err, tc.want)
			if tc.want == ErrSSOProfile.Error() && !errors.Is(err, ErrSSOProfile) {
				t.Fatal("profile error lost its sentinel identity")
			}
		})
	}
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"one second before expiry", func(c map[string]any) { c["exp"] = f.now.Add(time.Second).Unix() }},
		{"nbf at skew boundary", func(c map[string]any) { c["nbf"] = f.now.Add(time.Minute).Unix() }},
		{"optional nbf absent", func(c map[string]any) { delete(c, "nbf") }},
		{"maximum subject", func(c map[string]any) { c["sub"] = strings.Repeat("s", 255) }},
		{"minimum name", func(c map[string]any) { c["name"] = "Al" }},
		{"maximum name", func(c map[string]any) { c["name"] = strings.Repeat("n", 120) }},
		{"maximum email", func(c map[string]any) {
			c["email"] = strings.Repeat("a", 64) + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
		}},
		{"single audience array", func(c map[string]any) { c["aud"] = []string{entraTestClientID} }},
		{"matching authorized party", func(c map[string]any) { c["azp"] = entraTestClientID }},
		{"multiple audiences bound to client", func(c map[string]any) { c["aud"] = []string{entraTestClientID, "other"}; c["azp"] = entraTestClientID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := f.claims()
			tc.mutate(claims)
			f.respond(signEntraClaims(t, f.key, claims, "RS256"))
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
			want := core.SSOIdentity{Issuer: f.issuer, Subject: claims["sub"].(string), Name: strings.TrimSpace(claims["name"].(string)), Email: strings.ToLower(strings.TrimSpace(claims["email"].(string)))}
			if err != nil || identity != want {
				t.Fatalf("identity = %#v, %v; want %#v", identity, err, want)
			}
		})
	}
	for _, tokenNonce := range []string{entraTestNonce, ""} {
		t.Run("empty expected nonce/"+tokenNonce, func(t *testing.T) {
			claims := f.claims()
			claims["nonce"] = tokenNonce
			f.respond(signEntraClaims(t, f.key, claims, "RS256"))
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, "")
			assertEntraFailure(t, identity, err, mismatch)
		})
	}
}

func TestEntraSignatureAndTokenFailures(t *testing.T) {
	f := newEntraProviderFixture(t)
	client := f.client(t)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	valid := signEntraClaims(t, f.key, f.claims(), "RS256")
	parts := strings.Split(valid, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(strings.ReplaceAll(string(payload), "immutable-subject", "attacker-subject")))
	for _, tc := range []struct {
		name string
		raw  any
		want string
	}{
		{"missing id token", nil, "Microsoft did not return an identity token"},
		{"numeric id token", 42, "Microsoft did not return an identity token"},
		{"empty id token", "", "Microsoft identity token validation failed"},
		{"malformed id token", "raw-token-DO-NOT-EXPOSE", "Microsoft identity token validation failed"},
		{"forged signature", signEntraClaims(t, otherKey, f.claims(), "RS256"), "Microsoft identity token validation failed"},
		{"modified payload", strings.Join(parts, "."), "Microsoft identity token validation failed"},
		{"unsigned", "eyJhbGciOiJub25lIn0." + strings.Split(valid, ".")[1] + ".", "Microsoft identity token validation failed"},
		{"HS256 algorithm confusion", signEntraClaims(t, f.key, f.claims(), "HS256"), "Microsoft identity token validation failed"},
		{"unapproved RSA algorithm", signEntraClaims(t, f.key, f.claims(), "RS512"), "Microsoft identity token validation failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.respond(tc.raw)
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
			assertEntraFailure(t, identity, err, tc.want)
		})
	}
	// A new verifier must fetch keys; failure must not expose its response or JWT.
	t.Run("JWKS unavailable", func(t *testing.T) {
		client := f.client(t)
		f.respond(valid)
		f.mu.Lock()
		f.jwksStatus = http.StatusServiceUnavailable
		f.mu.Unlock()
		identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
		assertEntraFailure(t, identity, err, "Microsoft identity token validation failed")
	})
}

func TestEntraExchangeAndDiscoveryRedaction(t *testing.T) {
	f := newEntraProviderFixture(t)
	client := f.client(t)
	valid := signEntraClaims(t, f.key, f.claims(), "RS256")
	for _, tc := range []struct{ name, code, verifier string }{
		{"wrong code", "wrong-code", entraTestVerifier},
		{"empty code", "", entraTestVerifier},
		{"wrong PKCE verifier", entraTestCode, strings.Repeat("x", 43)},
		{"missing PKCE verifier", entraTestCode, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.respond(valid)
			identity, err := client.Authenticate(context.Background(), f.http, tc.code, tc.verifier, entraTestNonce)
			assertEntraFailure(t, identity, err, "Microsoft code exchange failed")
		})
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusInternalServerError, http.StatusOK} {
		t.Run(fmt.Sprintf("OAuth error %d", status), func(t *testing.T) {
			f.mu.Lock()
			f.status = status
			f.body = map[string]any{"error": "invalid_grant", "error_description": entraTestSecret + entraTestCode + valid, "error_uri": "https://example.test/" + entraTestVerifier}
			f.mu.Unlock()
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
			assertEntraFailure(t, identity, err, "Microsoft code exchange failed")
		})
	}
	t.Run("missing access token", func(t *testing.T) {
		f.respond(valid)
		f.mu.Lock()
		delete(f.body, "access_token")
		f.mu.Unlock()
		identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
		assertEntraFailure(t, identity, err, "Microsoft code exchange failed")
	})
	for _, tc := range []struct {
		name      string
		transport entraTransportFunc
	}{
		{"transport failure", func(*http.Request) (*http.Response, error) {
			return nil, errors.New(entraTestSecret + entraTestCode + valid)
		}},
		{"malformed token response", func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(entraTestSecret + valid))}, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity, err := client.Authenticate(context.Background(), &http.Client{Transport: tc.transport}, entraTestCode, entraTestVerifier, entraTestNonce)
			assertEntraFailure(t, identity, err, "Microsoft code exchange failed")
		})
	}
	t.Run("canceled exchange", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		identity, err := client.Authenticate(ctx, f.http, entraTestCode, entraTestVerifier, entraTestNonce)
		assertEntraFailure(t, identity, err, "Microsoft code exchange failed")
	})
	for _, tc := range []struct {
		name   string
		status int
		body   any
	}{
		{"provider unavailable", http.StatusServiceUnavailable, entraTestSecret + valid},
		{"invalid discovery document", http.StatusOK, entraTestSecret + valid},
		{"discovery issuer mismatch", http.StatusOK, map[string]any{"issuer": "https://attacker.example.test/" + entraTestSecret}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.mu.Lock()
			f.discoveryStatus, f.discoveryBody = tc.status, tc.body
			f.mu.Unlock()
			got, err := NewEntraClient(context.Background(), core.SSOConfiguration{Cloud: f.cloud, TenantID: entraTestTenant, ClientID: entraTestClientID}, entraTestSecret, entraTestRedirect, f.http)
			if got != nil || err == nil || err.Error() != "Microsoft provider discovery failed" || errors.Unwrap(err) != nil {
				t.Fatalf("discovery returned client %v, error %v", got, err)
			}
		})
	}
}

func TestEntraJWKSRetainsSafeClientAfterDiscoveryContextEnds(t *testing.T) {
	f := newEntraProviderFixture(t)
	var keyRequests atomic.Int32
	var boundedRequest atomic.Bool
	transport := f.http.Transport
	f.http.Transport = entraTransportFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/keys") {
			keyRequests.Add(1)
			_, hasDeadline := r.Context().Deadline()
			boundedRequest.Store(hasDeadline && r.Context().Err() == nil)
		}
		return transport.RoundTrip(r)
	})
	discoveryContext, cancelDiscovery := context.WithCancel(context.Background())
	client, err := NewEntraClient(discoveryContext, core.SSOConfiguration{Cloud: f.cloud, TenantID: entraTestTenant, ClientID: entraTestClientID}, entraTestSecret, entraTestRedirect, f.http)
	cancelDiscovery()
	if err != nil {
		t.Fatal(err)
	}
	// The later exchange client must not replace the retained JWKS client.
	exchangeClient := &http.Client{Timeout: 5 * time.Second, Transport: entraTransportFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/token") {
			return nil, errors.New("JWKS incorrectly used exchange client")
		}
		return transport.RoundTrip(r)
	})}
	f.respond(signEntraClaims(t, f.key, f.claims(), "RS256"))
	identity, err := client.Authenticate(context.Background(), exchangeClient, entraTestCode, entraTestVerifier, entraTestNonce)
	if err != nil || identity.Subject != "immutable-subject" || keyRequests.Load() != 1 || !boundedRequest.Load() {
		t.Fatalf("JWKS did not retain the live, timeout-bounded discovery client: identity=%#v, err=%v, requests=%d, bounded=%v", identity, err, keyRequests.Load(), boundedRequest.Load())
	}
}

func TestEntraBackgroundJWKSClientSafety(t *testing.T) {
	for _, behavior := range []string{"redirect", "deadline"} {
		t.Run(behavior, func(t *testing.T) {
			f := newEntraProviderFixture(t)
			transport := f.http.Transport
			var redirected atomic.Bool
			var deadlineApplied atomic.Bool
			f.http.Transport = entraTransportFunc(func(r *http.Request) (*http.Response, error) {
				if !strings.HasPrefix(f.issuer, "https://"+r.URL.Host+"/") {
					redirected.Store(true)
					return nil, errors.New("unexpected redirect destination")
				}
				if strings.HasSuffix(r.URL.Path, "/keys") {
					if behavior == "redirect" {
						return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://attacker.example.test/keys"}}, Body: io.NopCloser(strings.NewReader("provider-details-DO-NOT-EXPOSE")), Request: r}, nil
					}
					_, bounded := r.Context().Deadline()
					if !bounded {
						return nil, errors.New("unbounded background JWKS request")
					}
					<-r.Context().Done()
					deadlineApplied.Store(errors.Is(r.Context().Err(), context.DeadlineExceeded))
					return nil, r.Context().Err()
				}
				return transport.RoundTrip(r)
			})
			client := f.client(t)
			// Discovery has completed; shorten only the subsequent background fetch.
			f.http.Timeout = 20 * time.Millisecond
			f.respond(signEntraClaims(t, f.key, f.claims(), "RS256"))
			exchangeClient := &http.Client{Timeout: 5 * time.Second, Transport: transport}
			identity, err := client.Authenticate(context.Background(), exchangeClient, entraTestCode, entraTestVerifier, entraTestNonce)
			assertEntraFailure(t, identity, err, "Microsoft identity token validation failed")
			if redirected.Load() {
				t.Fatal("background JWKS fetch followed a redirect")
			}
			if behavior == "deadline" && !deadlineApplied.Load() {
				t.Fatal("background JWKS fetch did not obey the retained client's timeout")
			}
		})
	}
}
