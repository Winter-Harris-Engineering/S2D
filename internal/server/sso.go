package server

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

const ssoCookie = "s2d_sso_state"
const ssoCallback = "/api/v1/auth/entra/callback"

func (s *Server) ssoSecret(cfg core.SSOConfiguration) (string, error) {
	return appauth.DecryptSSOSecret(s.ssoKeyPath, cfg.Secret, ssoSecretContext(cfg))
}

func ssoSecretContext(cfg core.SSOConfiguration) string {
	registration := cfg.TenantID + ":" + cfg.ClientID
	// Preserve the authenticated data of existing schema-8 public credentials.
	if cfg.Cloud == "" || cfg.Cloud == core.AzurePublic {
		return registration
	}
	return string(cfg.Cloud) + ":" + registration
}

func (s *Server) ssoStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cfg, err := s.store.SSOConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	github, err := s.store.GitHubConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": cfg.Enabled, "githubEnabled": github.Enabled})
}

func (s *Server) getSSOConfiguration(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.SSOConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	_, secretErr := s.ssoSecret(cfg)
	github, err := s.store.GitHubConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	_, githubSecretErr := s.githubSecret(github)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"configuration": cfg, "secretConfigured": len(cfg.Secret) > 0, "secretAvailable": secretErr == nil, "redirectUri": s.publicURL + ssoCallback, "github": map[string]any{"configuration": github, "secretConfigured": len(github.Secret) > 0, "secretAvailable": githubSecretErr == nil, "redirectUri": s.publicURL + githubCallback}})
}

func (s *Server) saveSSOConfiguration(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Enabled      bool             `json:"enabled"`
		Cloud        *core.AzureCloud `json:"cloud"`
		TenantID     string           `json:"tenantId"`
		ClientID     string           `json:"clientId"`
		ClientSecret string           `json:"clientSecret"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.TenantID, input.ClientID = strings.ToLower(strings.TrimSpace(input.TenantID)), strings.ToLower(strings.TrimSpace(input.ClientID))
	for _, value := range []string{input.TenantID, input.ClientID} {
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil || id.String() != value {
			writeProblem(w, http.StatusBadRequest, "Tenant ID and Application ID must be GUIDs from the app registration")
			return
		}
	}
	if len(input.ClientSecret) > 4096 {
		writeProblem(w, http.StatusBadRequest, "client secret is too long")
		return
	}
	previous, err := s.store.SSOConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	cfg := core.SSOConfiguration{Enabled: input.Enabled, Cloud: previous.Cloud, TenantID: input.TenantID, ClientID: input.ClientID, Secret: []byte{}, Revision: uuid.NewString()}
	if input.Cloud != nil {
		cfg.Cloud = *input.Cloud
		if cfg.Cloud == "" {
			writeProblem(w, http.StatusBadRequest, "Select a supported Azure cloud")
			return
		}
	}
	if cfg.Cloud == "" {
		cfg.Cloud = core.AzurePublic
	}
	if _, err := appauth.EntraIssuer(cfg.Cloud, cfg.TenantID); err != nil {
		writeProblem(w, http.StatusBadRequest, "Select a supported Azure cloud")
		return
	}
	if ssoSecretContext(cfg) == ssoSecretContext(previous) {
		cfg.Secret = previous.Secret
	}
	if input.ClientSecret != "" {
		cfg.Secret, err = appauth.EncryptSSOSecret(s.ssoKeyPath, input.ClientSecret, ssoSecretContext(cfg))
		if err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	if cfg.Enabled {
		if _, err = s.ssoSecret(cfg); err != nil {
			writeProblem(w, http.StatusBadRequest, "Enter a client secret before enabling SSO; a changed cloud or registration or missing encryption key requires a replacement secret")
			return
		}
		origin, parseErr := url.Parse(s.publicURL)
		if parseErr != nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Scheme != "https" && (origin.Scheme != "http" || (origin.Hostname() != "localhost" && origin.Hostname() != "127.0.0.1" && origin.Hostname() != "127.0.0.2" && origin.Hostname() != "::1"))) {
			writeProblem(w, http.StatusBadRequest, "SSO requires a public HTTPS URL (HTTP is only allowed for local development)")
			return
		}
	}
	if cfg.Secret == nil {
		cfg.Secret = []byte{}
	}
	if err = s.store.SaveSSOConfiguration(r.Context(), cfg); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "sso.configuration_updated", "sso", "entra", "Microsoft Entra ID", "Updated SSO configuration")
	s.getSSOConfiguration(w, r)
}

func (s *Server) accountSSO(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	linked, err := s.store.HasSSOIdentity(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	user, err := s.store.AuthUserByID(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	cfg, err := s.store.SSOConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	github, err := s.store.GitHubConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	githubLinked, err := s.store.HasGitHubIdentity(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"linked": linked, "enabled": cfg.Enabled, "githubLinked": githubLinked, "githubEnabled": github.Enabled, "passwordLogin": user.PasswordHash != ""})
}

func (s *Server) linkSSO(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := s.store.AuthUserByID(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if !appauth.CheckPassword(user.PasswordHash, input.Password) || cookieToken(r) == "" || appauth.HashToken(cookieToken(r)) != currentSessionHash(r) {
		writeProblem(w, http.StatusUnauthorized, "Confirm your current password in a browser session to connect Microsoft")
		return
	}
	sessions, err := s.store.ListSessions(r.Context(), user.User.ID, currentSessionHash(r))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	for _, session := range sessions {
		if session.Current && session.Kind == "browser" {
			s.beginSSO(w, r, user.User.ID, currentSessionHash(r), "/account")
			return
		}
	}
	writeProblem(w, http.StatusUnauthorized, "Confirm your current password in a browser session to connect Microsoft")
}

func safeSSOReturnTo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.IsAbs() || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 || strings.HasPrefix(u.Path, "/api/") || u.Path == "/login" {
		return "/"
	}
	// Keep a plain page anchor, such as #comment-<ID> in a comment's link, so
	// signing in returns to the same place on the page.
	if u.Fragment != "" && strings.IndexFunc(u.Fragment, notAnchorRune) < 0 {
		return u.RequestURI() + "#" + u.Fragment
	}
	return u.RequestURI()
}

func notAnchorRune(r rune) bool {
	return !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
}

func (s *Server) startSSO(w http.ResponseWriter, r *http.Request) {
	s.beginSSO(w, r, "", "", safeSSOReturnTo(r.URL.Query().Get("returnTo")))
}

func (s *Server) beginSSO(w http.ResponseWriter, r *http.Request, linkUserID, sessionHash, returnTo string) {
	cfg, err := s.store.SSOConfiguration(r.Context())
	if err != nil || !cfg.Enabled {
		s.ssoFailure(w, r, "unavailable")
		return
	}
	secret, err := s.ssoSecret(cfg)
	if err != nil {
		s.ssoFailure(w, r, "configuration")
		return
	}
	client, err := appauth.NewEntraClient(r.Context(), cfg, secret, s.publicURL+ssoCallback, s.ssoHTTPClient)
	if err != nil {
		s.ssoFailure(w, r, "configuration")
		return
	}
	state, stateHash, err := newToken(32)
	if err != nil {
		s.ssoFailure(w, r, "unavailable")
		return
	}
	flow := core.SSOFlow{StateHash: stateHash, Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier(), ReturnTo: returnTo, LinkUserID: linkUserID, SessionHash: sessionHash, Revision: cfg.Revision, ExpiresAt: time.Now().Add(10 * time.Minute)}
	if err = s.store.CreateSSOFlow(r.Context(), flow); err != nil {
		s.ssoFailure(w, r, "unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: ssoCookie, Value: state, Path: "/api/v1/auth/entra", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	w.Header().Set("Cache-Control", "no-store")
	location := client.OAuth.AuthCodeURL(state, oidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier), oauth2.SetAuthURLParam("response_mode", "query"), oauth2.SetAuthURLParam("prompt", "select_account"))
	if linkUserID != "" {
		writeJSON(w, http.StatusOK, map[string]string{"url": location})
		return
	}
	http.Redirect(w, r, location, http.StatusFound)
}

func (s *Server) completeSSO(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.SetCookie(w, &http.Cookie{Name: ssoCookie, Value: "", Path: "/api/v1/auth/entra", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(ssoCookie)
	if err != nil || len(state) < 32 || len(state) > 128 || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
		s.ssoFailure(w, r, "expired")
		return
	}
	flow, err := s.store.ConsumeSSOFlow(r.Context(), appauth.HashToken(state))
	if err != nil {
		s.ssoFailure(w, r, "expired")
		return
	}
	if r.URL.Query().Get("error") != "" {
		s.ssoFailure(w, r, "denied")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" || len(code) > 16384 {
		s.ssoFailure(w, r, "expired")
		return
	}
	cfg, err := s.store.SSOConfiguration(r.Context())
	if err != nil || !cfg.Enabled || cfg.Revision != flow.Revision {
		s.ssoFailure(w, r, "unavailable")
		return
	}
	if flow.LinkUserID != "" {
		user, err := s.store.SessionUser(r.Context(), appauth.HashToken(cookieToken(r)))
		if err != nil || user.ID != flow.LinkUserID || appauth.HashToken(cookieToken(r)) != flow.SessionHash {
			s.ssoFailure(w, r, "expired")
			return
		}
	}
	secret, err := s.ssoSecret(cfg)
	if err != nil {
		s.ssoFailure(w, r, "configuration")
		return
	}
	client, err := appauth.NewEntraClient(r.Context(), cfg, secret, s.publicURL+ssoCallback, s.ssoHTTPClient)
	if err != nil {
		s.ssoFailure(w, r, "configuration")
		return
	}
	identity, err := client.Authenticate(r.Context(), s.ssoHTTPClient, code, flow.Verifier, flow.Nonce)
	if errors.Is(err, appauth.ErrSSOProfile) {
		s.ssoFailure(w, r, "profile")
		return
	}
	if err != nil {
		s.ssoFailure(w, r, "identity")
		return
	}
	user, err := s.store.ResolveSSOIdentity(r.Context(), identity, flow.LinkUserID, flow.Revision, flow.SessionHash)
	if errors.Is(err, core.ErrConflict) {
		s.ssoFailure(w, r, "conflict")
		return
	}
	if err != nil {
		s.ssoFailure(w, r, "denied")
		return
	}
	if flow.LinkUserID != "" {
		s.recordAuditForActor(r, user.ID, "user.sso_linked", "user", user.ID, user.DisplayName, "Connected Microsoft sign-in")
	}
	if err = s.issueBrowserSession(w, r, user); err != nil {
		s.ssoFailure(w, r, "unavailable")
		return
	}
	s.logSSOResult(r, "entra", "success")
	http.Redirect(w, r, flow.ReturnTo, http.StatusFound)
}

func (s *Server) ssoFailure(w http.ResponseWriter, r *http.Request, code string) {
	s.logSSOResult(r, "entra", code)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Never reflect provider error descriptions, codes, tokens, or secrets.
	if r.Method == http.MethodPost {
		writeProblem(w, http.StatusServiceUnavailable, "Microsoft sign-in is unavailable. Ask an administrator to check SSO configuration.")
		return
	}
	target := "/login"
	if cookieToken(r) != "" {
		target = "/account"
	}
	http.Redirect(w, r, target+"?ssoError="+code, http.StatusSeeOther)
}
