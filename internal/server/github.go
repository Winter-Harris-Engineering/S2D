package server

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

const githubCookie = "s2d_github_state"
const githubCallback = "/api/v1/auth/github/callback"

var githubClientID = regexp.MustCompile(`^[A-Za-z0-9._-]{4,255}$`)

func githubSecretContext(cfg core.GitHubConfiguration) string {
	origin, _, _ := appauth.GitHubOrigin(cfg.Mode, cfg.EnterpriseURL)
	return "github:" + origin + ":" + cfg.ClientID
}

func (s *Server) githubSecret(cfg core.GitHubConfiguration) (string, error) {
	return appauth.DecryptSSOSecret(s.ssoKeyPath, cfg.Secret, githubSecretContext(cfg))
}

func (s *Server) getGitHubConfiguration(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GitHubConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	_, secretErr := s.githubSecret(cfg)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"configuration": cfg, "secretConfigured": len(cfg.Secret) > 0, "secretAvailable": secretErr == nil, "redirectUri": s.publicURL + githubCallback})
}

func (s *Server) saveGitHubConfiguration(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Enabled       bool   `json:"enabled"`
		Mode          string `json:"mode"`
		EnterpriseURL string `json:"enterpriseUrl"`
		ClientID      string `json:"clientId"`
		ClientSecret  string `json:"clientSecret"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	input.Mode = strings.TrimSpace(input.Mode)
	if input.Mode == "" {
		input.Mode = "public"
	}
	input.EnterpriseURL = strings.TrimSpace(input.EnterpriseURL)
	origin, _, err := appauth.GitHubOrigin(input.Mode, input.EnterpriseURL)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.Mode == "enterprise" {
		input.EnterpriseURL = origin
	}
	input.ClientID = strings.TrimSpace(input.ClientID)
	if !githubClientID.MatchString(input.ClientID) || len(input.ClientSecret) > 4096 {
		writeProblem(w, http.StatusBadRequest, "Enter a valid GitHub OAuth client ID and a secret no longer than 4096 characters")
		return
	}
	previous, err := s.store.GitHubConfiguration(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	cfg := core.GitHubConfiguration{Enabled: input.Enabled, Mode: input.Mode, EnterpriseURL: input.EnterpriseURL, ClientID: input.ClientID, Secret: []byte{}, Revision: uuid.NewString()}
	if githubSecretContext(cfg) == githubSecretContext(previous) {
		cfg.Secret = previous.Secret
	}
	if input.ClientSecret != "" {
		cfg.Secret, err = appauth.EncryptSSOSecret(s.ssoKeyPath, input.ClientSecret, githubSecretContext(cfg))
		if err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	if cfg.Enabled {
		if _, err = s.githubSecret(cfg); err != nil {
			writeProblem(w, http.StatusBadRequest, "Enter a GitHub client secret before enabling sign-in; a changed server or client ID requires a replacement secret")
			return
		}
		public, parseErr := url.Parse(s.publicURL)
		if parseErr != nil || public.Host == "" || public.User != nil || public.RawQuery != "" || public.Fragment != "" || (public.Scheme != "https" && (public.Scheme != "http" || (public.Hostname() != "localhost" && public.Hostname() != "127.0.0.1" && public.Hostname() != "127.0.0.2" && public.Hostname() != "::1"))) {
			writeProblem(w, http.StatusBadRequest, "GitHub sign-in requires a public HTTPS URL (HTTP is only allowed for local development)")
			return
		}
	}
	if cfg.Secret == nil {
		cfg.Secret = []byte{}
	}
	if err = s.store.SaveGitHubConfiguration(r.Context(), cfg); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "sso.configuration_updated", "sso", "github", "GitHub OAuth", "Updated GitHub sign-in configuration")
	s.getGitHubConfiguration(w, r)
}

func (s *Server) linkGitHub(w http.ResponseWriter, r *http.Request) {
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
		writeProblem(w, http.StatusUnauthorized, "Confirm your current password in a browser session to connect GitHub")
		return
	}
	sessions, err := s.store.ListSessions(r.Context(), user.User.ID, currentSessionHash(r))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	for _, session := range sessions {
		if session.Current && session.Kind == "browser" {
			s.beginGitHub(w, r, user.User.ID, currentSessionHash(r), "/account")
			return
		}
	}
	writeProblem(w, http.StatusUnauthorized, "Confirm your current password in a browser session to connect GitHub")
}

func (s *Server) startGitHub(w http.ResponseWriter, r *http.Request) {
	s.beginGitHub(w, r, "", "", safeSSOReturnTo(r.URL.Query().Get("returnTo")))
}

func (s *Server) beginGitHub(w http.ResponseWriter, r *http.Request, linkUserID, sessionHash, returnTo string) {
	cfg, err := s.store.GitHubConfiguration(r.Context())
	if err != nil || !cfg.Enabled {
		s.githubFailure(w, r, "unavailable")
		return
	}
	secret, err := s.githubSecret(cfg)
	if err != nil {
		s.githubFailure(w, r, "configuration")
		return
	}
	client, err := appauth.NewGitHubClient(cfg, secret, s.publicURL+githubCallback)
	if err != nil {
		s.githubFailure(w, r, "configuration")
		return
	}
	state, stateHash, err := newToken(32)
	if err != nil {
		s.githubFailure(w, r, "unavailable")
		return
	}
	flow := core.SSOFlow{StateHash: stateHash, Verifier: oauth2.GenerateVerifier(), ReturnTo: returnTo, LinkUserID: linkUserID, SessionHash: sessionHash, Revision: cfg.Revision, ExpiresAt: time.Now().Add(10 * time.Minute)}
	if err = s.store.CreateGitHubFlow(r.Context(), flow); err != nil {
		s.githubFailure(w, r, "unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: githubCookie, Value: state, Path: "/api/v1/auth/github", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	w.Header().Set("Cache-Control", "no-store")
	location := client.OAuth.AuthCodeURL(state, oauth2.S256ChallengeOption(flow.Verifier))
	if linkUserID != "" {
		writeJSON(w, http.StatusOK, map[string]string{"url": location})
		return
	}
	http.Redirect(w, r, location, http.StatusFound)
}

func (s *Server) completeGitHub(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.SetCookie(w, &http.Cookie{Name: githubCookie, Value: "", Path: "/api/v1/auth/github", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(githubCookie)
	if err != nil || len(state) < 32 || len(state) > 128 || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 {
		s.githubFailure(w, r, "expired")
		return
	}
	flow, err := s.store.ConsumeGitHubFlow(r.Context(), appauth.HashToken(state))
	if err != nil {
		s.githubFailure(w, r, "expired")
		return
	}
	if r.URL.Query().Get("error") != "" {
		s.githubFailure(w, r, "denied")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" || len(code) > 16384 {
		s.githubFailure(w, r, "expired")
		return
	}
	cfg, err := s.store.GitHubConfiguration(r.Context())
	if err != nil || !cfg.Enabled || cfg.Revision != flow.Revision {
		s.githubFailure(w, r, "unavailable")
		return
	}
	if flow.LinkUserID != "" {
		user, err := s.store.SessionUser(r.Context(), appauth.HashToken(cookieToken(r)))
		if err != nil || user.ID != flow.LinkUserID || appauth.HashToken(cookieToken(r)) != flow.SessionHash {
			s.githubFailure(w, r, "expired")
			return
		}
	}
	secret, err := s.githubSecret(cfg)
	if err != nil {
		s.githubFailure(w, r, "configuration")
		return
	}
	client, err := appauth.NewGitHubClient(cfg, secret, s.publicURL+githubCallback)
	if err != nil {
		s.githubFailure(w, r, "configuration")
		return
	}
	identity, err := client.Authenticate(r.Context(), s.ssoHTTPClient, code, flow.Verifier)
	if errors.Is(err, appauth.ErrGitHubProfile) {
		s.githubFailure(w, r, "profile")
		return
	}
	if err != nil {
		s.githubFailure(w, r, "identity")
		return
	}
	user, err := s.store.ResolveGitHubIdentity(r.Context(), identity, flow.LinkUserID, flow.Revision, flow.SessionHash)
	if errors.Is(err, core.ErrConflict) {
		s.githubFailure(w, r, "conflict")
		return
	}
	if err != nil {
		s.githubFailure(w, r, "denied")
		return
	}
	if flow.LinkUserID != "" {
		s.recordAuditForActor(r, user.ID, "user.sso_linked", "user", user.ID, user.DisplayName, "Connected GitHub sign-in")
	}
	if err = s.issueBrowserSession(w, r, user); err != nil {
		s.githubFailure(w, r, "unavailable")
		return
	}
	s.logSSOResult(r, "github", "success")
	http.Redirect(w, r, flow.ReturnTo, http.StatusFound)
}

func (s *Server) githubFailure(w http.ResponseWriter, r *http.Request, code string) {
	s.logSSOResult(r, "github", code)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost {
		writeProblem(w, http.StatusServiceUnavailable, "GitHub sign-in is unavailable. Ask an administrator to check its configuration.")
		return
	}
	target := "/login"
	if cookieToken(r) != "" {
		target = "/account"
	}
	http.Redirect(w, r, target+"?githubError="+code, http.StatusSeeOther)
}
