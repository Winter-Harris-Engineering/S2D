package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"
	"s2d/internal/core"
)

type githubTransport func(*http.Request) (*http.Response, error)

func (f githubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func githubResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func TestGitHubOriginsAndOAuth(t *testing.T) {
	for _, tc := range []struct{ mode, input, origin, api string }{
		{"public", "", "https://github.com", "https://api.github.com"},
		{"enterprise", "https://GHE.example.test/", "https://ghe.example.test", "https://ghe.example.test/api/v3"},
	} {
		origin, api, err := GitHubOrigin(tc.mode, tc.input)
		if err != nil || origin != tc.origin || api != tc.api {
			t.Fatalf("GitHubOrigin(%q,%q) = %q,%q,%v", tc.mode, tc.input, origin, api, err)
		}
		client, err := NewGitHubClient(core.GitHubConfiguration{Mode: tc.mode, EnterpriseURL: tc.input, ClientID: "Iv1.test"}, "secret", "https://s2d.example.test/api/v1/auth/github/callback")
		if err != nil || client.Issuer != origin || client.APIURL != api || client.OAuth.Endpoint.AuthURL != origin+"/login/oauth/authorize" || client.OAuth.Endpoint.TokenURL != origin+"/login/oauth/access_token" || client.OAuth.Endpoint.AuthStyle != oauth2.AuthStyleInParams || strings.Join(client.OAuth.Scopes, " ") != "read:user user:email" {
			t.Fatalf("OAuth configuration: %+v %v", client, err)
		}
		verifier := oauth2.GenerateVerifier()
		q, _ := url.Parse(client.OAuth.AuthCodeURL("random-state", oauth2.S256ChallengeOption(verifier)))
		challenge := sha256.Sum256([]byte(verifier))
		if q.Query().Get("state") != "random-state" || q.Query().Get("code_challenge_method") != "S256" || q.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) || q.Query().Get("scope") != "read:user user:email" {
			t.Fatalf("unsafe authorization request: %s", q)
		}
	}
	for _, input := range []struct{ mode, server string }{{"unknown", ""}, {"public", "https://evil.test"}, {"enterprise", "http://ghe.test"}, {"enterprise", "https://user@ghe.test"}, {"enterprise", "https://ghe.test/path"}, {"enterprise", "https://ghe.test?x=1"}, {"enterprise", "https://ghe.test/#frag"}, {"enterprise", "https://github.com"}, {"enterprise", "https://api.github.com"}, {"enterprise", "https://bad host"}, {"enterprise", "://invalid"}, {"enterprise", ""}} {
		if _, _, err := GitHubOrigin(input.mode, input.server); err == nil {
			t.Fatalf("accepted %q %q", input.mode, input.server)
		}
		if client, err := NewGitHubClient(core.GitHubConfiguration{Mode: input.mode, EnterpriseURL: input.server}, "", ""); err == nil || client != nil {
			t.Fatalf("constructed invalid client: %+v %v", client, err)
		}
	}
}

func TestGitHubIdentityAndProfileFailures(t *testing.T) {
	client, err := NewGitHubClient(core.GitHubConfiguration{Mode: "public", ClientID: "Iv1.test"}, "secret", "https://s2d.test/callback")
	if err != nil {
		t.Fatal(err)
	}
	profile := `{"id":42,"login":"octocat","name":"Octo Cat","email":"unverified@example.test"}`
	emails := `[{"email":"wrong@example.test","primary":false,"verified":true},{"email":"octo@example.test","primary":true,"verified":true}]`
	var tokenStatus, userStatus, emailsStatus = 200, 200, 200
	var tokenBody = `{"access_token":"temporary-token","token_type":"bearer"}`
	var failingPath string
	transport := githubTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == failingPath {
			return nil, errors.New("private provider diagnostic")
		}
		switch r.URL.String() {
		case "https://github.com/login/oauth/access_token":
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.Form.Get("client_id") != "Iv1.test" || r.Form.Get("client_secret") != "secret" || r.Form.Get("code") != "one-time-code" || r.Form.Get("code_verifier") != "verifier" || r.Form.Get("redirect_uri") != "https://s2d.test/callback" {
				t.Errorf("bad token exchange: %v", r.Form)
			}
			return githubResponse(r, tokenStatus, tokenBody), nil
		case "https://api.github.com/user":
			if r.Header.Get("Authorization") != "Bearer temporary-token" || r.Header.Get("Accept") != "application/vnd.github+json" {
				t.Errorf("bad profile request headers: %v", r.Header)
			}
			return githubResponse(r, userStatus, profile), nil
		case "https://api.github.com/user/emails":
			if r.Header.Get("Authorization") != "Bearer temporary-token" {
				t.Error("missing email bearer token")
			}
			return githubResponse(r, emailsStatus, emails), nil
		}
		return nil, errors.New("unexpected destination")
	})
	httpClient := &http.Client{Transport: transport}
	authenticate := func() (core.SSOIdentity, error) {
		return client.Authenticate(context.Background(), httpClient, "one-time-code", "verifier")
	}
	identity, err := authenticate()
	if err != nil || identity != (core.SSOIdentity{Issuer: "https://github.com", Subject: "42", Name: "Octo Cat", Email: "octo@example.test"}) {
		t.Fatalf("verified identity: %+v %v", identity, err)
	}
	profile = `{"id":42,"login":"octocat","name":null}`
	identity, err = authenticate()
	if err != nil || identity.Name != "octocat" {
		t.Fatalf("login fallback: %+v %v", identity, err)
	}
	for _, tc := range []struct {
		name, token, profile, emails, failingPath string
		tokenStatus, userStatus, emailsStatus     int
		profileError                              bool
	}{
		{"exchange denied", `{}`, "", "", "", 400, 200, 200, false},
		{"missing token", `{"token_type":"bearer"}`, "", "", "", 200, 200, 200, false},
		{"wrong token type", `{"access_token":"temporary-token","token_type":"mac"}`, "", "", "", 200, 200, 200, false},
		{"token transport", "", "", "", "/login/oauth/access_token", 200, 200, 200, false},
		{"user status", "", "", "", "", 200, 403, 200, false},
		{"user transport", "", "", "", "/user", 200, 200, 200, false},
		{"user malformed", "", `{`, "", "", 200, 200, 200, false},
		{"user trailing", "", `{} {}`, "", "", 200, 200, 200, false},
		{"missing id", "", `{"login":"octocat"}`, "", "", 200, 200, 200, true},
		{"missing login", "", `{"id":42}`, "", "", 200, 200, 200, true},
		{"email status", "", "", "", "", 200, 200, 403, false},
		{"email transport", "", "", "", "/user/emails", 200, 200, 200, false},
		{"email malformed", "", "", `{`, "", 200, 200, 200, false},
		{"email trailing", "", "", `[] {}`, "", 200, 200, 200, false},
		{"email unverified", "", "", `[{"email":"octo@example.test","primary":true,"verified":false}]`, "", 200, 200, 200, true},
		{"email not primary", "", "", `[{"email":"octo@example.test","primary":false,"verified":true}]`, "", 200, 200, 200, true},
		{"invalid email", "", "", `[{"email":"bad","primary":true,"verified":true}]`, "", 200, 200, 200, true},
		{"long email", "", "", `[{"email":"` + strings.Repeat("a", 250) + `@example.test","primary":true,"verified":true}]`, "", 200, 200, 200, true},
		{"short name", "", `{"id":42,"login":"a","name":"a"}`, "", "", 200, 200, 200, true},
		{"long name", "", `{"id":42,"login":"octocat","name":"` + strings.Repeat("x", 121) + `"}`, "", "", 200, 200, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokenBody, tokenStatus, userStatus, emailsStatus, failingPath = `{"access_token":"temporary-token","token_type":"bearer"}`, tc.tokenStatus, tc.userStatus, tc.emailsStatus, tc.failingPath
			profile, emails = `{"id":42,"login":"octocat","name":"Octo Cat"}`, `[{"email":"octo@example.test","primary":true,"verified":true}]`
			if tc.token != "" {
				tokenBody = tc.token
			}
			if tc.profile != "" {
				profile = tc.profile
			}
			if tc.emails != "" {
				emails = tc.emails
			}
			got, err := authenticate()
			if got != (core.SSOIdentity{}) || err == nil || errors.Is(err, ErrGitHubProfile) != tc.profileError || strings.Contains(err.Error(), "private provider diagnostic") {
				t.Fatalf("unexpected failure: %+v %v", got, err)
			}
		})
	}
	client.APIURL = "://broken"
	if _, err := authenticate(); err == nil {
		t.Fatal("invalid profile endpoint accepted")
	}
}
