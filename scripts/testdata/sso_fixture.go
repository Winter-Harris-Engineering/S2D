// Standalone SSO provider fixture for browser E2E. This is never compiled into
// s2d-server; production calls the configured Microsoft or GitHub provider.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"s2d/internal/server"
	"s2d/internal/store/sqlite"
)

const tenantID = "11111111-1111-4111-8111-111111111111"
const clientID = "22222222-2222-4222-8222-222222222222"
const clientSecret = "fixture-client-secret-only"

type transport struct{ provider *url.URL }

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	if r.URL.Host == "login.microsoftonline.com" || r.URL.Host == "login.microsoftonline.us" || r.URL.Host == "login.partner.microsoftonline.cn" || r.URL.Host == "github.com" || r.URL.Host == "api.github.com" || r.URL.Host == "ghe.fixture.test" {
		copy.Header.Set("X-Fixture-Authority", r.URL.Host)
		copy.URL.Scheme, copy.URL.Host = t.provider.Scheme, t.provider.Host
		copy.Host = t.provider.Host
	} else if r.URL.Host != t.provider.Host {
		return nil, fmt.Errorf("fixture refuses external endpoint")
	}
	return http.DefaultTransport.RoundTrip(copy)
}

type grant struct {
	query    url.Values
	identity string
}

func main() {
	data := flag.String("data", "", "isolated data directory")
	web := flag.String("web", "web/dist", "compiled frontend")
	output := flag.String("output", "", "fixture metadata path")
	flag.Parse()
	if *data == "" || *output == "" {
		panic("data and output are required")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "fixture-key"))
	must(err)
	var mu sync.Mutex
	grants := map[string]grant{}
	githubGrants := map[string]grant{}
	var requests []string
	var providerURL string
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, value any) {
		w.Header().Set("Content-Type", "application/json")
		must(json.NewEncoder(w).Encode(value))
	}
	mux.HandleFunc("/"+tenantID+"/v2.0/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"issuer": "https://" + r.Header.Get("X-Fixture-Authority") + "/" + tenantID + "/v2.0", "authorization_endpoint": providerURL + "/authorize?authority=" + url.QueryEscape(r.Header.Get("X-Fixture-Authority")), "token_endpoint": providerURL + "/token", "jwks_uri": providerURL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		write(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "fixture-key", Algorithm: "RS256", Use: "sig"}}})
	})
	login := template.Must(template.New("login").Parse(`<!doctype html><html lang="en"><title>Signed test identity provider</title><h1>Signed test identity provider</h1><form method="post"><label>Test account <select name="identity"><option value="new">New developer</option><option value="renamed">Renamed developer</option><option value="admin">Existing administrator</option><option value="missing">Missing email</option></select></label><button name="decision" value="approve">Approve sign-in</button><button name="decision" value="deny">Deny sign-in</button><button name="decision" value="tamper">Tamper state</button></form></html>`))
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != clientID || q.Get("scope") != "openid profile email" || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("response_type") != "code" {
			http.Error(w, "incorrect authorization request", 400)
			return
		}
		if r.Method == "GET" {
			must(login.Execute(w, nil))
			return
		}
		must(r.ParseForm())
		callback, err := url.Parse(q.Get("redirect_uri"))
		must(err)
		params := url.Values{"state": {q.Get("state")}}
		switch r.PostForm.Get("decision") {
		case "deny":
			params.Set("error", "access_denied")
			params.Set("error_description", "private provider diagnostic")
		case "tamper":
			params.Set("state", strings.Repeat("x", 43))
			params.Set("code", "tampered")
		default:
			code := rand.Text()
			mu.Lock()
			grants[code] = grant{q, r.PostForm.Get("identity")}
			mu.Unlock()
			params.Set("code", code)
		}
		callback.RawQuery = params.Encode()
		http.Redirect(w, r, callback.String(), 303)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		must(r.ParseForm())
		mu.Lock()
		g, ok := grants[r.Form.Get("code")]
		delete(grants, r.Form.Get("code"))
		mu.Unlock()
		challenge := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || r.Form.Get("client_secret") != clientSecret || r.Form.Get("client_id") != clientID || r.Form.Get("redirect_uri") != g.query.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(challenge[:]) != g.query.Get("code_challenge") || r.Form.Get("grant_type") != "authorization_code" {
			w.WriteHeader(400)
			write(w, map[string]string{"error": "invalid_grant"})
			return
		}
		name, email, sub := "New Developer", "new@sso.test", "new-subject"
		if g.query.Get("authority") != "login.microsoftonline.us" {
			email = "new@" + g.query.Get("authority")
		}
		switch g.identity {
		case "renamed":
			name, email = "Renamed Developer", "renamed@sso.test"
		case "admin":
			name, email, sub = "SSO Administrator", "admin@sso.test", "admin-subject"
		case "missing":
			name, email, sub = "Missing Email", "", "missing-subject"
		}
		claims := map[string]any{"iss": "https://" + g.query.Get("authority") + "/" + tenantID + "/v2.0", "aud": clientID, "sub": sub, "tid": tenantID, "name": name, "email": email, "nonce": g.query.Get("nonce"), "iat": time.Now().Unix(), "nbf": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Minute).Unix(), "groups": []string{"ignored-group"}, "roles": []string{"admin"}}
		encoded, err := json.Marshal(claims)
		must(err)
		signed, err := signer.Sign(encoded)
		must(err)
		raw, err := signed.CompactSerialize()
		must(err)
		write(w, map[string]any{"id_token": raw, "access_token": "ignored-access-token", "token_type": "Bearer", "expires_in": 60})
	})
	githubLogin := template.Must(template.New("github-login").Parse(`<!doctype html><html lang="en"><title>GitHub test identity provider</title><h1>GitHub test identity provider</h1><form method="post"><label>GitHub test account <select name="identity"><option value="new">New developer</option><option value="admin">Existing administrator</option><option value="unverified">Unverified email</option></select></label><button name="decision" value="approve">Approve GitHub sign-in</button><button name="decision" value="deny">Deny GitHub sign-in</button><button name="decision" value="tamper">Tamper GitHub state</button></form></html>`))
	mux.HandleFunc("/github/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != "Iv1.fixture" || q.Get("scope") != "read:user user:email" || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("state") == "" {
			http.Error(w, "incorrect GitHub authorization request", 400)
			return
		}
		if r.Method == http.MethodGet {
			must(githubLogin.Execute(w, nil))
			return
		}
		must(r.ParseForm())
		callback, err := url.Parse(q.Get("redirect_uri"))
		must(err)
		params := url.Values{"state": {q.Get("state")}}
		switch r.PostForm.Get("decision") {
		case "deny":
			params.Set("error", "access_denied")
		case "tamper":
			params.Set("state", strings.Repeat("x", 43))
			params.Set("code", "tampered")
		default:
			code := rand.Text()
			mu.Lock()
			githubGrants[code] = grant{q, r.PostForm.Get("identity")}
			mu.Unlock()
			params.Set("code", code)
		}
		callback.RawQuery = params.Encode()
		http.Redirect(w, r, callback.String(), http.StatusSeeOther)
	})
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		must(r.ParseForm())
		mu.Lock()
		g, ok := githubGrants[r.Form.Get("code")]
		mu.Unlock()
		challenge := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !ok || r.Form.Get("client_secret") != clientSecret || r.Form.Get("client_id") != "Iv1.fixture" || r.Form.Get("redirect_uri") != g.query.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(challenge[:]) != g.query.Get("code_challenge") || r.Form.Get("grant_type") != "authorization_code" {
			w.WriteHeader(400)
			write(w, map[string]string{"error": "invalid_grant"})
			return
		}
		write(w, map[string]any{"access_token": "github-fixture-" + r.Form.Get("code"), "token_type": "bearer"})
	})
	githubProfile := func(w http.ResponseWriter, r *http.Request) {
		code := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer github-fixture-")
		mu.Lock()
		g, ok := githubGrants[code]
		mu.Unlock()
		if !ok || code == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer github-fixture-") {
			http.Error(w, "invalid GitHub fixture token", 401)
			return
		}
		id, name, email := int64(42), "GitHub Developer", "github@sso.test"
		if g.query.Get("authority") == "ghe.fixture.test" {
			email = "enterprise-github@sso.test"
		}
		if g.identity == "admin" {
			id, name, email = 77, "GitHub Administrator", "admin@sso.test"
		}
		if g.identity == "unverified" {
			id, name, email = 88, "Unverified Developer", "unverified@sso.test"
		}
		if strings.Contains(r.URL.Path, "/emails") {
			write(w, []map[string]any{{"email": email, "primary": true, "verified": g.identity != "unverified"}})
			return
		}
		write(w, map[string]any{"id": id, "login": strings.ToLower(strings.ReplaceAll(name, " ", "-")), "name": name})
	}
	mux.HandleFunc("/user", githubProfile)
	mux.HandleFunc("/user/emails", githubProfile)
	mux.HandleFunc("/api/v3/user", githubProfile)
	mux.HandleFunc("/api/v3/user/emails", githubProfile)
	mux.HandleFunc("/requests", func(w http.ResponseWriter, r *http.Request) { mu.Lock(); defer mu.Unlock(); write(w, requests) })
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/requests" {
			mu.Lock()
			requests = append(requests, r.URL.Path)
			mu.Unlock()
		}
		mux.ServeHTTP(w, r)
	}))
	defer provider.Close()
	providerURL = provider.URL
	providerParsed, err := url.Parse(providerURL)
	must(err)
	dbPath := filepath.Join(*data, "sso.db")
	store, err := sqlite.Open(dbPath)
	must(err)
	defer store.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	baseURL := "http://" + listener.Addr().String()
	setupToken := rand.Text()
	app := server.New(store, server.Options{PublicURL: baseURL, WebDir: *web, SSOKeyPath: dbPath + ".sso-key", SSOHTTPClient: &http.Client{Transport: transport{providerParsed}, Timeout: 10 * time.Second}, Logger: slog.New(slog.NewJSONHandler(os.Stderr, nil)), SetupToken: setupToken})
	metadata, err := json.Marshal(map[string]string{"baseURL": baseURL, "providerURL": providerURL, "tenantID": tenantID, "clientID": clientID, "setupToken": setupToken})
	must(err)
	must(os.WriteFile(*output, metadata, 0600))
	must(http.Serve(listener, app))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
