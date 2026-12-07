package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
	"s2d/internal/releases"
	"s2d/internal/store/sqlite"
)

const sessionCookie = "s2d_session"

type Options struct {
	PublicURL             string
	WebDir                string
	SecureCookies         bool
	AuthAttemptsPerMinute int
	Logger                *slog.Logger
	SSOKeyPath            string
	SSOHTTPClient         *http.Client
	// ReleaseHTTPClient reads the release source; nil selects releases.HTTPClient.
	ReleaseHTTPClient *http.Client
	// Background, when set, runs automatic update checks until it is canceled.
	Background context.Context
	// TrustedProxies lists the reverse proxies whose X-Forwarded-For header
	// identifies clients for authentication rate limiting.
	TrustedProxies []netip.Prefix
	// SetupToken must accompany the first administrator setup request. Setup
	// is refused when it is empty.
	SetupToken string
}

type storeBackend interface {
	SSOConfiguration(context.Context) (core.SSOConfiguration, error)
	GitHubConfiguration(context.Context) (core.GitHubConfiguration, error)
	SaveGitHubConfiguration(context.Context, core.GitHubConfiguration) error
	CreateGitHubFlow(context.Context, core.SSOFlow) error
	ConsumeGitHubFlow(context.Context, string) (core.SSOFlow, error)
	HasGitHubIdentity(context.Context, string) (bool, error)
	ResolveGitHubIdentity(context.Context, core.SSOIdentity, string, string, string) (core.User, error)
	SaveSSOConfiguration(context.Context, core.SSOConfiguration) error
	CreateSSOFlow(context.Context, core.SSOFlow) error
	ConsumeSSOFlow(context.Context, string) (core.SSOFlow, error)
	HasSSOIdentity(context.Context, string) (bool, error)
	ResolveSSOIdentity(context.Context, core.SSOIdentity, string, string, string) (core.User, error)
	SetupRequired(context.Context) (bool, error)
	BootstrapAdmin(context.Context, string, string, string) (core.User, error)
	CreateUser(context.Context, string, string, string, core.Role) (core.User, error)
	ListUsers(context.Context) ([]core.User, error)
	UserByEmail(context.Context, string) (sqlite.AuthUser, error)
	UserByID(context.Context, string) (core.User, error)
	ResetUserPassword(context.Context, string, string) error
	AuthUserByID(context.Context, string) (sqlite.AuthUser, error)
	UpdateAccount(context.Context, string, string, string) (core.User, error)
	UpdatePassword(context.Context, string, string, string) error
	UpdateUser(context.Context, string, core.Role, bool) (core.User, error)
	DeleteUser(context.Context, string, string) error
	CreateSession(context.Context, string, string, string, time.Time) error
	SessionUser(context.Context, string) (core.User, error)
	DeleteSession(context.Context, string) error
	ListSessions(context.Context, string, string) ([]core.Session, error)
	DeleteUserSession(context.Context, string, string) error
	DeleteOtherSessions(context.Context, string, string) error
	CreateOrganization(context.Context, string) (core.Organization, error)
	UpdateOrganization(context.Context, string, string) (core.Organization, error)
	DeleteOrganization(context.Context, string) error
	ListOrganizations(context.Context, string, bool) ([]core.Organization, error)
	OrganizationForUser(context.Context, string, string, bool) (core.Organization, error)
	AddOrganizationMember(context.Context, string, string) error
	ListDirectOrganizationMembers(context.Context, string) ([]core.User, error)
	ListOrganizationMembers(context.Context, string) ([]core.User, error)
	ListOrganizationMemberships(context.Context, string) ([]core.OrganizationMembership, error)
	RemoveOrganizationMember(context.Context, string, string) error
	CreateTeam(context.Context, string, string) (core.Team, error)
	ListTeams(context.Context, string, bool) ([]core.Team, error)
	ListOrganizationTeams(context.Context, string) ([]core.Team, error)
	AddTeamMember(context.Context, string, string) error
	ListTeamMembers(context.Context, string) ([]core.User, error)
	RemoveTeamMember(context.Context, string, string) error
	DeleteTeam(context.Context, string) error
	CreateProject(context.Context, string, string, bool, string, string) (core.Project, error)
	ListProjects(context.Context, string, bool) ([]core.Project, error)
	ListOrganizationProjects(context.Context, string, string, bool) ([]core.Project, error)
	ProjectForUser(context.Context, string, string, bool) (core.Project, error)
	ListProjectMembers(context.Context, string) ([]core.ProjectMember, error)
	ListDirectProjectMembers(context.Context, string) ([]core.ProjectMember, error)
	ListProjectTeams(context.Context, string) ([]core.ProjectTeamAccess, error)
	SetProjectTeam(context.Context, string, string, core.ProjectRole) error
	RemoveProjectTeam(context.Context, string, string) error
	SetProjectMember(context.Context, string, string, core.ProjectRole) error
	RemoveProjectMember(context.Context, string, string) error
	UpdateProject(context.Context, string, string, string) error
	DeleteProject(context.Context, string) error
	TransferProjectOwner(context.Context, string, string) error
	ListWorkItems(context.Context, string) ([]core.WorkItem, error)
	CreateWorkItem(context.Context, string, string, string, string, core.WorkItemStatus, core.WorkItemPriority, string) (core.WorkItem, error)
	UpdateWorkItem(context.Context, string, string, string, string, string, core.WorkItemStatus, core.WorkItemPriority, string) (core.WorkItem, error)
	ListWorkItemActivity(context.Context, string, string) ([]core.WorkItemActivity, error)
	ListWorkItemsDetailed(context.Context, string) ([]core.WorkItem, error)
	WorkItemByNumber(context.Context, string, int64) (core.WorkItem, error)
	CreateWorkItemDetailed(context.Context, string, string, core.WorkItemChanges) (core.WorkItem, error)
	UpdateWorkItemDetailed(context.Context, string, string, string, core.WorkItemChanges) (core.WorkItem, error)
	ListProjectLabels(context.Context, string) ([]core.ProjectLabel, error)
	CreateProjectLabel(context.Context, string, string, string) (core.ProjectLabel, error)
	DeleteProjectLabel(context.Context, string, string) error
	ListProjectMilestones(context.Context, string) ([]core.ProjectMilestone, error)
	CreateProjectMilestone(context.Context, string, string, string, *time.Time) (core.ProjectMilestone, error)
	UpdateProjectMilestone(context.Context, string, string, string, string, *time.Time, bool) (core.ProjectMilestone, error)
	DeleteProjectMilestone(context.Context, string, string) error
	ListWorkItemComments(context.Context, string, string) ([]core.WorkItemComment, error)
	CreateWorkItemComment(context.Context, string, string, string, string) (core.WorkItemComment, error)
	DeleteWorkItemComment(context.Context, string, string, string, string, bool) error
	DeleteWorkItem(context.Context, string, string) error
	RecordAudit(context.Context, string, string, string, string, string, string) error
	ListAudit(context.Context) ([]core.AuditEvent, error)
	Ready(context.Context) error
	CreateDeviceAuthorization(context.Context, string, string, string, time.Time) error
	ApproveDeviceAuthorization(context.Context, string, string) error
	ConsumeDeviceAuthorization(context.Context, string) (sqlite.DeviceAuthorization, error)
	UpdateSettings(context.Context) (core.UpdateSettings, error)
	SaveUpdateSettings(context.Context, core.UpdateSettings) error
}

var (
	hashPassword = appauth.HashPassword
	newToken     = appauth.NewToken
	newUserCode  = appauth.NewUserCode
)

type Server struct {
	store         storeBackend
	publicURL     string
	webDir        string
	secureCookies bool
	logger        *slog.Logger
	ssoKeyPath    string
	ssoHTTPClient *http.Client
	releaseHTTP   *http.Client
	updates       updateState
	// setupTokenHash is empty when no setup token was configured.
	setupTokenHash string
}

func New(store *sqlite.Store, options Options) http.Handler {
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{store: store, publicURL: strings.TrimRight(options.PublicURL, "/"), webDir: options.WebDir, secureCookies: options.SecureCookies, logger: logger, ssoKeyPath: options.SSOKeyPath, ssoHTTPClient: options.SSOHTTPClient, releaseHTTP: options.ReleaseHTTPClient}
	if options.SetupToken != "" {
		s.setupTokenHash = appauth.HashToken(options.SetupToken)
	}
	if s.ssoHTTPClient == nil {
		s.ssoHTTPClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if s.releaseHTTP == nil {
		s.releaseHTTP = releases.HTTPClient()
	}
	if options.Background != nil {
		go s.runAutomaticUpdateChecks(options.Background, updateCheckDelay, updateCheckPoll)
	}
	router := chi.NewRouter()
	router.Use(s.requestLogger, s.securityHeaders, s.recoverRequests, newAuthRateLimiter(options.AuthAttemptsPerMinute, options.TrustedProxies, logger).middleware, s.sameOrigin)
	router.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", s.health)
		r.Get("/ready", s.readiness)
		r.Get("/setup", s.setupStatus)
		r.Post("/setup", s.bootstrap)
		r.Post("/auth/login", s.login)
		r.Post("/auth/logout", s.logout)
		r.Get("/auth/sso", s.ssoStatus)
		r.Get("/auth/entra/start", s.startSSO)
		r.Get("/auth/entra/callback", s.completeSSO)
		r.Get("/auth/github/start", s.startGitHub)
		r.Get("/auth/github/callback", s.completeGitHub)
		r.Post("/auth/device/start", s.startDeviceAuthorization)
		r.Post("/auth/device/token", s.deviceToken)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Get("/me", s.me)
			r.Route("/account", func(r chi.Router) {
				r.Patch("/profile", s.updateAccountProfile)
				r.Get("/sso", s.accountSSO)
				r.Post("/sso/link", s.linkSSO)
				r.Post("/github/link", s.linkGitHub)
				r.Post("/password", s.updateAccountPassword)
				r.Get("/sessions", s.listAccountSessions)
				r.Delete("/sessions", s.revokeOtherSessions)
				r.Delete("/sessions/{sessionID}", s.revokeSession)
			})
			r.Post("/auth/device/approve", s.approveDeviceAuthorization)
			r.Get("/organizations", s.listOrganizations)
			r.Get("/organizations/{organizationID}", s.getOrganization)
			r.Get("/organizations/{organizationID}/members", s.listOrganizationMembers)
			r.Get("/organizations/{organizationID}/memberships", s.listOrganizationMemberships)
			r.Get("/organizations/{organizationID}/teams", s.listOrganizationTeams)
			r.Get("/organizations/{organizationID}/projects", s.listOrganizationProjects)
			r.Get("/teams", s.listTeams)
			r.Route("/projects", func(r chi.Router) {
				r.Get("/", s.listProjects)
				r.Post("/", s.createProject)
				r.Get("/{projectID}", s.getProject)
				r.Patch("/{projectID}", s.updateProject)
				r.Delete("/{projectID}", s.deleteProject)
				r.Put("/{projectID}/owner/{userID}", s.transferProjectOwner)
				r.Get("/{projectID}/labels", s.listProjectLabels)
				r.Post("/{projectID}/labels", s.createProjectLabel)
				r.Delete("/{projectID}/labels/{labelID}", s.deleteProjectLabel)
				r.Get("/{projectID}/milestones", s.listProjectMilestones)
				r.Post("/{projectID}/milestones", s.createProjectMilestone)
				r.Patch("/{projectID}/milestones/{milestoneID}", s.updateProjectMilestone)
				r.Delete("/{projectID}/milestones/{milestoneID}", s.deleteProjectMilestone)
				r.Get("/{projectID}/work-items", s.listWorkItems)
				r.Get("/{projectID}/work-items/by-number/{number}", s.getWorkItemByNumber)
				r.Delete("/{projectID}/work-items/by-number/{number}", s.deleteWorkItemByNumber)
				r.Post("/{projectID}/work-items", s.createWorkItem)
				r.Get("/{projectID}/work-items/{workItemID}/activity", s.listWorkItemActivity)
				r.Get("/{projectID}/work-items/{workItemID}/comments", s.listWorkItemComments)
				r.Post("/{projectID}/work-items/{workItemID}/comments", s.createWorkItemComment)
				r.Delete("/{projectID}/work-items/{workItemID}/comments/{commentID}", s.deleteWorkItemComment)
				r.Patch("/{projectID}/work-items/{workItemID}", s.updateWorkItem)
				r.Get("/{projectID}/members", s.listProjectMembers)
				r.Get("/{projectID}/direct-members", s.listDirectProjectMembers)
				r.Put("/{projectID}/members/{userID}", s.setProjectMember)
				r.Delete("/{projectID}/members/{userID}", s.removeProjectMember)
				r.Get("/{projectID}/teams", s.listProjectTeams)
				r.Put("/{projectID}/teams/{teamID}", s.setProjectTeam)
				r.Delete("/{projectID}/teams/{teamID}", s.removeProjectTeam)
			})

			r.Route("/admin", func(r chi.Router) {
				r.Use(s.requireAdmin)
				r.Get("/updates", s.updatesStatus)
				r.Post("/updates/check", s.checkUpdates)
				r.Put("/updates/settings", s.saveUpdateSettings)
				r.Put("/updates/token", s.saveUpdateToken)
				r.Delete("/updates/token", s.removeUpdateToken)
				r.Get("/sso", s.getSSOConfiguration)
				r.Put("/sso", s.saveSSOConfiguration)
				r.Get("/github-sso", s.getGitHubConfiguration)
				r.Put("/github-sso", s.saveGitHubConfiguration)
				r.Get("/users", s.listUsers)
				r.Post("/users", s.createUser)
				r.Patch("/users/{userID}", s.updateUser)
				r.Delete("/users/{userID}", s.deleteUser)
				r.Post("/users/{userID}/reset-password", s.resetUserPassword)
				r.Get("/audit", s.listAudit)
				r.Post("/organizations", s.createOrganization)
				r.Patch("/organizations/{organizationID}", s.updateOrganization)
				r.Delete("/organizations/{organizationID}", s.deleteOrganization)
				r.Get("/organizations/{organizationID}/members", s.listDirectOrganizationMembers)
				r.Put("/organizations/{organizationID}/members/{userID}", s.addOrganizationMember)
				r.Delete("/organizations/{organizationID}/members/{userID}", s.removeOrganizationMember)
				r.Post("/teams", s.createTeam)
				r.Delete("/teams/{teamID}", s.deleteTeam)
				r.Get("/teams/{teamID}/members", s.listTeamMembers)
				r.Put("/teams/{teamID}/members/{userID}", s.addTeamMember)
				r.Delete("/teams/{teamID}/members/{userID}", s.removeTeamMember)
			})
		})
	})
	router.NotFound(s.serveWeb)
	return router
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "s2d", "apiVersion": "v1", "version": core.Version})
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	required, err := s.store.SetupRequired(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"setupRequired": required})
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Password    string `json:"password"`
		SetupToken  string `json:"setupToken"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	required, err := s.store.SetupRequired(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if !required {
		writeProblem(w, http.StatusConflict, core.ErrSetupCompleted.Error())
		return
	}
	// Check the token before hashing so anonymous requests cannot spend
	// password-hashing work.
	if !s.validSetupToken(input.SetupToken) {
		writeProblem(w, http.StatusForbidden, "setup token is invalid; copy the current token from the server log")
		return
	}
	if !validateIdentity(w, input.DisplayName, input.Email, input.Password) {
		return
	}
	hash, err := hashPassword(input.Password)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := s.store.BootstrapAdmin(r.Context(), input.DisplayName, input.Email, hash)
	if errors.Is(err, core.ErrSetupCompleted) {
		writeProblem(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := s.issueBrowserSession(w, r, user); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAuditForActor(r, user.ID, "system.bootstrapped", "user", user.ID, user.DisplayName, "Created the breakglass administrator")
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) validSetupToken(token string) bool {
	if s.setupTokenHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(appauth.HashToken(strings.TrimSpace(token))), []byte(s.setupTokenHash)) == 1
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	result, err := s.store.UserByEmail(r.Context(), input.Email)
	if err != nil || result.User.Disabled || !appauth.CheckPassword(result.PasswordHash, input.Password) {
		writeProblem(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	if err := s.issueBrowserSession(w, r, result.User); err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": result.User})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if token := cookieToken(r); token != "" {
		if err := s.store.DeleteSession(r.Context(), appauth.HashToken(token)); err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": currentUser(r)})
}

func (s *Server) updateAccountProfile(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	}
	if !decodeJSON(w, r, &input) || !validateProfile(w, input.DisplayName, input.Email) {
		return
	}
	user, err := s.store.UpdateAccount(r.Context(), currentUser(r).ID, input.DisplayName, input.Email)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "account.profile_updated", "user", user.ID, user.DisplayName, "Updated display name or email")
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) updateAccountPassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := appauth.ValidatePassword(input.NewPassword); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.store.AuthUserByID(r.Context(), currentUser(r).ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if !appauth.CheckPassword(result.PasswordHash, input.CurrentPassword) {
		writeProblem(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	hash, err := hashPassword(input.NewPassword)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdatePassword(r.Context(), result.User.ID, hash, currentSessionHash(r)); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "account.password_changed", "user", result.User.ID, result.User.DisplayName, "Revoked every other active session")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAccountSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessions(r.Context(), currentUser(r).ID, currentSessionHash(r))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": nonNil(sessions)})
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	if sessionID == currentSessionHash(r) {
		writeProblem(w, http.StatusConflict, "sign out to end the current session")
		return
	}
	if err := s.store.DeleteUserSession(r.Context(), currentUser(r).ID, sessionID); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "account.session_revoked", "session", sessionID, "Session", "Revoked one active session")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteOtherSessions(r.Context(), currentUser(r).ID, currentSessionHash(r)); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "account.other_sessions_revoked", "user", currentUser(r).ID, currentUser(r).DisplayName, "Revoked every other active session")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) issueBrowserSession(w http.ResponseWriter, r *http.Request, user core.User) error {
	raw, hash, err := newToken(32)
	if err != nil {
		return err
	}
	expires := time.Now().Add(12 * time.Hour)
	if err := s.store.CreateSession(r.Context(), hash, user.ID, "browser", expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: raw, Path: "/", HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteLaxMode, Expires: expires})
	return nil
}

func (s *Server) startDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ClientName string `json:"clientName"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.ClientName) == "" {
		input.ClientName = "s2d CLI"
	}
	if len(input.ClientName) > 100 {
		writeProblem(w, http.StatusBadRequest, "clientName must not exceed 100 characters")
		return
	}
	raw, hash, err := newToken(32)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	userCode, err := newUserCode()
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	expires := time.Now().Add(10 * time.Minute)
	if err := s.store.CreateDeviceAuthorization(r.Context(), hash, userCode, strings.TrimSpace(input.ClientName), expires); err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"deviceCode": raw, "userCode": userCode, "verificationUri": s.publicURL + "/device", "verificationUriComplete": s.publicURL + "/device?code=" + url.QueryEscape(userCode), "expiresIn": 600, "interval": 2,
	})
}

func (s *Server) approveDeviceAuthorization(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserCode string `json:"userCode"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := s.store.ApproveDeviceAuthorization(r.Context(), appauth.NormalizeUserCode(input.UserCode), currentUser(r).ID); errors.Is(err, core.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "device code is invalid or expired")
		return
	} else if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "account.device_approved", "user", currentUser(r).ID, currentUser(r).DisplayName, "Approved a CLI device login")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deviceToken(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DeviceCode string `json:"deviceCode"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	authorization, err := s.store.ConsumeDeviceAuthorization(r.Context(), appauth.HashToken(input.DeviceCode))
	if errors.Is(err, core.ErrNotFound) {
		writeProblem(w, http.StatusBadRequest, "invalid device code")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if time.Now().After(authorization.ExpiresAt) || authorization.Consumed && !authorization.Approved {
		writeProblem(w, http.StatusGone, "device code expired")
		return
	}
	if !authorization.Approved {
		writeProblem(w, http.StatusPreconditionRequired, "authorization pending")
		return
	}
	if authorization.Granted {
		raw, hash, err := newToken(32)
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		expires := time.Now().Add(90 * 24 * time.Hour)
		if err := s.store.CreateSession(r.Context(), hash, authorization.UserID, "cli", expires); err != nil {
			s.internalError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"accessToken": raw, "tokenType": "Bearer", "expiresAt": expires.UTC()})
		return
	}
	writeProblem(w, http.StatusConflict, "device code already used")
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "users", users, func(user core.User) string { return user.DisplayName + " " + user.Email })
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		DisplayName string    `json:"displayName"`
		Email       string    `json:"email"`
		Password    string    `json:"password"`
		Role        core.Role `json:"role"`
	}
	if !decodeJSON(w, r, &input) || !validateIdentity(w, input.DisplayName, input.Email, input.Password) {
		return
	}
	if !input.Role.Valid() {
		writeProblem(w, http.StatusBadRequest, "role must be admin or user")
		return
	}
	hash, _ := hashPassword(input.Password)
	user, err := s.store.CreateUser(r.Context(), input.DisplayName, input.Email, hash, input.Role)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "user.created", "user", user.ID, user.DisplayName, "Created a "+string(user.Role)+" account")
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Role     core.Role `json:"role"`
		Disabled bool      `json:"disabled"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.Role.Valid() {
		writeProblem(w, http.StatusBadRequest, "role must be admin or user")
		return
	}
	user, err := s.store.UpdateUser(r.Context(), chi.URLParam(r, "userID"), input.Role, input.Disabled)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "user.updated", "user", user.ID, user.DisplayName, fmt.Sprintf("Role %s; disabled %t", user.Role, user.Disabled))
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) listOrganizations(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	organizations, err := s.store.ListOrganizations(r.Context(), user.ID, user.Role == core.RoleAdmin)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "organizations", organizations, func(organization core.Organization) string { return organization.Name + " " + organization.Slug })
}

func (s *Server) createOrganization(w http.ResponseWriter, r *http.Request) {
	var input struct{ Name string }
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	organization, err := s.store.CreateOrganization(r.Context(), input.Name)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "organization.created", "organization", organization.ID, organization.Name, "Created the organization")
	writeJSON(w, http.StatusCreated, map[string]any{"organization": organization})
}

func (s *Server) getOrganization(w http.ResponseWriter, r *http.Request) {
	organization, ok := s.authorizedOrganization(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"organization": organization})
}

func (s *Server) updateOrganization(w http.ResponseWriter, r *http.Request) {
	var input struct{ Name string }
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	organization, err := s.store.UpdateOrganization(r.Context(), chi.URLParam(r, "organizationID"), input.Name)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "organization.updated", "organization", organization.ID, organization.Name, "Updated organization settings")
	writeJSON(w, http.StatusOK, map[string]any{"organization": organization})
}

func (s *Server) listOrganizationMembers(w http.ResponseWriter, r *http.Request) {
	organizationID := chi.URLParam(r, "organizationID")
	if _, ok := s.authorizedOrganization(w, r); !ok {
		return
	}
	users, err := s.store.ListOrganizationMembers(r.Context(), organizationID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": nonNil(users)})
}

func (s *Server) listOrganizationMemberships(w http.ResponseWriter, r *http.Request) {
	organizationID := chi.URLParam(r, "organizationID")
	if _, ok := s.authorizedOrganization(w, r); !ok {
		return
	}
	memberships, err := s.store.ListOrganizationMemberships(r.Context(), organizationID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"memberships": nonNil(memberships)})
}

func (s *Server) listOrganizationTeams(w http.ResponseWriter, r *http.Request) {
	organizationID := chi.URLParam(r, "organizationID")
	if _, ok := s.authorizedOrganization(w, r); !ok {
		return
	}
	teams, err := s.store.ListOrganizationTeams(r.Context(), organizationID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "teams", teams, func(team core.Team) string { return team.Name + " " + team.Slug })
}

func (s *Server) listOrganizationProjects(w http.ResponseWriter, r *http.Request) {
	organizationID := chi.URLParam(r, "organizationID")
	if _, ok := s.authorizedOrganization(w, r); !ok {
		return
	}
	user := currentUser(r)
	projects, err := s.store.ListOrganizationProjects(r.Context(), organizationID, user.ID, user.Role == core.RoleAdmin)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "projects", projects, func(project core.Project) string {
		return project.Name + " " + project.Slug + " " + project.Description
	})
}

func (s *Server) listDirectOrganizationMembers(w http.ResponseWriter, r *http.Request) {
	organizationID := chi.URLParam(r, "organizationID")
	if _, err := s.store.OrganizationForUser(r.Context(), organizationID, currentUser(r).ID, true); handleStoreError(w, err) {
		return
	}
	users, err := s.store.ListDirectOrganizationMembers(r.Context(), organizationID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": nonNil(users)})
}

func (s *Server) addOrganizationMember(w http.ResponseWriter, r *http.Request) {
	if err := s.store.AddOrganizationMember(r.Context(), chi.URLParam(r, "organizationID"), chi.URLParam(r, "userID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "organization.member_added", "organization", chi.URLParam(r, "organizationID"), chi.URLParam(r, "organizationID"), "Added user "+chi.URLParam(r, "userID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeOrganizationMember(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RemoveOrganizationMember(r.Context(), chi.URLParam(r, "organizationID"), chi.URLParam(r, "userID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "organization.member_removed", "organization", chi.URLParam(r, "organizationID"), chi.URLParam(r, "organizationID"), "Removed user "+chi.URLParam(r, "userID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTeams(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	teams, err := s.store.ListTeams(r.Context(), user.ID, user.Role == core.RoleAdmin)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "teams", teams, func(team core.Team) string { return team.Name + " " + team.Slug })
}

func (s *Server) createTeam(w http.ResponseWriter, r *http.Request) {
	var input struct{ OrganizationID, Name string }
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	if input.OrganizationID == "" {
		writeProblem(w, http.StatusBadRequest, "organizationId is required")
		return
	}
	team, err := s.store.CreateTeam(r.Context(), input.OrganizationID, input.Name)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "team.created", "team", team.ID, team.Name, "Created in organization "+team.OrganizationID)
	writeJSON(w, http.StatusCreated, map[string]any{"team": team})
}

func (s *Server) addTeamMember(w http.ResponseWriter, r *http.Request) {
	if err := s.store.AddTeamMember(r.Context(), chi.URLParam(r, "teamID"), chi.URLParam(r, "userID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "team.member_added", "team", chi.URLParam(r, "teamID"), chi.URLParam(r, "teamID"), "Added user "+chi.URLParam(r, "userID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTeamMembers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListTeamMembers(r.Context(), chi.URLParam(r, "teamID"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": nonNil(users)})
}

func (s *Server) removeTeamMember(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RemoveTeamMember(r.Context(), chi.URLParam(r, "teamID"), chi.URLParam(r, "userID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "team.member_removed", "team", chi.URLParam(r, "teamID"), chi.URLParam(r, "teamID"), "Removed user "+chi.URLParam(r, "userID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	projects, err := s.store.ListProjects(r.Context(), user.ID, user.Role == core.RoleAdmin)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "projects", projects, func(project core.Project) string {
		return project.Name + " " + project.Slug + " " + project.Description
	})
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		OrganizationID string `json:"organizationId"`
		Name           string `json:"name"`
		Description    string `json:"description"`
	}
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	if len(input.Description) > 2000 {
		writeProblem(w, http.StatusBadRequest, "description must not exceed 2000 characters")
		return
	}
	if strings.TrimSpace(input.OrganizationID) == "" {
		writeProblem(w, http.StatusBadRequest, "organizationId is required")
		return
	}
	user := currentUser(r)
	project, err := s.store.CreateProject(r.Context(), user.ID, input.OrganizationID, user.Role == core.RoleAdmin, input.Name, input.Description)
	if handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.created", "project", project.ID, project.Name, "Created the project")
	writeJSON(w, http.StatusCreated, map[string]any{"project": project})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	if len(input.Description) > 2000 {
		writeProblem(w, http.StatusBadRequest, "description must not exceed 2000 characters")
		return
	}
	if err := s.store.UpdateProject(r.Context(), project.ID, input.Name, input.Description); handleStoreError(w, err) {
		return
	}
	project.Name = strings.TrimSpace(input.Name)
	project.Slug = core.Slugify(input.Name)
	project.Description = strings.TrimSpace(input.Description)
	s.recordAudit(r, "project.updated", "project", project.ID, project.Name, "Updated project settings")
	writeJSON(w, http.StatusOK, map[string]any{"project": project})
}

type workItemInput struct {
	Title           string                `json:"title"`
	Description     string                `json:"description"`
	AcceptanceNotes string                `json:"acceptanceNotes"`
	DueAt           string                `json:"dueAt"`
	MilestoneID     string                `json:"milestoneId"`
	LabelIDs        []string              `json:"labelIds"`
	Status          core.WorkItemStatus   `json:"status"`
	Priority        core.WorkItemPriority `json:"priority"`
	AssigneeID      string                `json:"assigneeId"`
}

func (s *Server) listWorkItems(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	items, err := s.store.ListWorkItemsDetailed(r.Context(), project.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	items, valid := filterWorkItems(w, r, items)
	if !valid {
		return
	}
	writePage(w, r, "items", items, func(item core.WorkItem) string {
		return fmt.Sprintf("%d %s %s %s", item.Number, item.Title, item.Description, item.AcceptanceNotes)
	})
}

func (s *Server) createWorkItem(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input workItemInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if input.Status == "" {
		input.Status = core.WorkItemBacklog
	}
	if input.Priority == "" {
		input.Priority = core.WorkItemMedium
	}
	if !validateWorkItem(w, input) {
		return
	}
	changes := workItemChanges(input)
	item, err := s.store.CreateWorkItemDetailed(r.Context(), project.ID, currentUser(r).ID, changes)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"item": item})
}

func (s *Server) updateWorkItem(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input workItemInput
	if !decodeJSON(w, r, &input) || !validateWorkItem(w, input) {
		return
	}
	changes := workItemChanges(input)
	item, err := s.store.UpdateWorkItemDetailed(r.Context(), project.ID, chi.URLParam(r, "workItemID"), currentUser(r).ID, changes)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) listWorkItemActivity(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	activity, err := s.store.ListWorkItemActivity(r.Context(), project.ID, chi.URLParam(r, "workItemID"))
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": nonNil(activity)})
}

func (s *Server) listProjectMembers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, false); !ok {
		return
	}
	members, err := s.store.ListProjectMembers(r.Context(), chi.URLParam(r, "projectID"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": nonNil(members)})
}

func (s *Server) listDirectProjectMembers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, true); !ok {
		return
	}
	members, err := s.store.ListDirectProjectMembers(r.Context(), chi.URLParam(r, "projectID"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": nonNil(members)})
}

func (s *Server) listProjectTeams(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, false); !ok {
		return
	}
	teams, err := s.store.ListProjectTeams(r.Context(), chi.URLParam(r, "projectID"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": nonNil(teams)})
}

func (s *Server) setProjectMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, true); !ok {
		return
	}
	var input struct {
		Role core.ProjectRole `json:"role"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.Role.ValidGrant() {
		writeProblem(w, http.StatusBadRequest, "role must be editor or viewer")
		return
	}
	if err := s.store.SetProjectMember(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "userID"), input.Role); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.member_granted", "project", chi.URLParam(r, "projectID"), chi.URLParam(r, "projectID"), fmt.Sprintf("Granted user %s %s access", chi.URLParam(r, "userID"), input.Role))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeProjectMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, true); !ok {
		return
	}
	if err := s.store.RemoveProjectMember(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "userID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.member_removed", "project", chi.URLParam(r, "projectID"), chi.URLParam(r, "projectID"), "Removed user "+chi.URLParam(r, "userID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setProjectTeam(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, true); !ok {
		return
	}
	var input struct {
		Role core.ProjectRole `json:"role"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !input.Role.ValidGrant() {
		writeProblem(w, http.StatusBadRequest, "role must be editor or viewer")
		return
	}
	if err := s.store.SetProjectTeam(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "teamID"), input.Role); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.team_granted", "project", chi.URLParam(r, "projectID"), chi.URLParam(r, "projectID"), fmt.Sprintf("Granted team %s %s access", chi.URLParam(r, "teamID"), input.Role))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeProjectTeam(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizedProject(w, r, true); !ok {
		return
	}
	if err := s.store.RemoveProjectTeam(r.Context(), chi.URLParam(r, "projectID"), chi.URLParam(r, "teamID")); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.team_removed", "project", chi.URLParam(r, "projectID"), chi.URLParam(r, "projectID"), "Removed team "+chi.URLParam(r, "teamID"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authorizedProject(w http.ResponseWriter, r *http.Request, ownerOnly bool) (core.Project, bool) {
	user := currentUser(r)
	project, err := s.store.ProjectForUser(r.Context(), chi.URLParam(r, "projectID"), user.ID, user.Role == core.RoleAdmin)
	if errors.Is(err, core.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "project not found")
		return core.Project{}, false
	}
	if err != nil {
		s.internalError(w, r, err)
		return core.Project{}, false
	}
	if ownerOnly && project.CurrentRole != core.ProjectOwner && user.Role != core.RoleAdmin {
		writeProblem(w, http.StatusForbidden, "project owner access is required")
		return core.Project{}, false
	}
	return project, true
}

func (s *Server) authorizedProjectEditor(w http.ResponseWriter, r *http.Request) (core.Project, bool) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return core.Project{}, false
	}
	user := currentUser(r)
	if user.Role != core.RoleAdmin && project.CurrentRole != core.ProjectOwner && project.CurrentRole != core.ProjectEditor {
		writeProblem(w, http.StatusForbidden, "project editor access is required")
		return core.Project{}, false
	}
	return project, true
}

func (s *Server) authorizedOrganization(w http.ResponseWriter, r *http.Request) (core.Organization, bool) {
	user := currentUser(r)
	organization, err := s.store.OrganizationForUser(r.Context(), chi.URLParam(r, "organizationID"), user.ID, user.Role == core.RoleAdmin)
	if errors.Is(err, core.ErrNotFound) {
		writeProblem(w, http.StatusNotFound, "organization not found")
		return core.Organization{}, false
	}
	if err != nil {
		s.internalError(w, r, err)
		return core.Organization{}, false
	}
	return organization, true
}

type contextKey string

const (
	userKey        contextKey = "current-user"
	sessionHashKey contextKey = "current-session-hash"
)

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			token = cookieToken(r)
		}
		if token == "" {
			writeProblem(w, http.StatusUnauthorized, "authentication required")
			return
		}
		sessionHash := appauth.HashToken(token)
		user, err := s.store.SessionUser(r.Context(), sessionHash)
		if err != nil {
			writeProblem(w, http.StatusUnauthorized, "session is invalid or expired")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, user)
		ctx = context.WithValue(ctx, sessionHashKey, sessionHash)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r).Role != core.RoleAdmin {
			writeProblem(w, http.StatusForbidden, "administrator access is required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" && !s.originAllowed(r, origin) {
				writeProblem(w, http.StatusForbidden, "cross-origin requests are not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(r *http.Request, origin string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if strings.EqualFold(origin, s.publicURL) {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeProblem(w, http.StatusNotFound, "endpoint not found")
		return
	}
	if s.webDir == "" {
		http.NotFound(w, r)
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		http.NotFound(w, r)
		return
	}
	asset := filepath.Join(s.webDir, clean)
	if clean != "." {
		if info, err := os.Stat(asset); err == nil && !info.IsDir() {
			http.ServeFile(w, r, asset)
			return
		}
	}
	index := filepath.Join(s.webDir, "index.html")
	if _, err := os.Stat(index); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, index)
}

func (s *Server) internalError(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.Error("request failed", "error_type", fmt.Sprintf("%T", err), "request_id", middleware.GetReqID(r.Context()))
	writeProblem(w, http.StatusInternalServerError, "an internal error occurred")
}

func currentUser(r *http.Request) core.User {
	user, _ := r.Context().Value(userKey).(core.User)
	return user
}

func currentSessionHash(r *http.Request) string {
	value, _ := r.Context().Value(sessionHashKey).(string)
	return value
}

func bearerToken(r *http.Request) string {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

func cookieToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func validateIdentity(w http.ResponseWriter, displayName, email, password string) bool {
	if !validateProfile(w, displayName, email) {
		return false
	}
	if err := appauth.ValidatePassword(password); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

func validateProfile(w http.ResponseWriter, displayName, email string) bool {
	if len(strings.TrimSpace(displayName)) < 2 || len(displayName) > 100 {
		writeProblem(w, http.StatusBadRequest, "displayName must be between 2 and 100 characters")
		return false
	}
	address, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil || !strings.EqualFold(address.Address, strings.TrimSpace(email)) || len(email) > 254 {
		writeProblem(w, http.StatusBadRequest, "a valid email is required")
		return false
	}
	return true
}

func validateResourceName(w http.ResponseWriter, name string) bool {
	if len(strings.TrimSpace(name)) < 2 || len(name) > 100 {
		writeProblem(w, http.StatusBadRequest, "name must be between 2 and 100 characters")
		return false
	}
	if core.Slugify(name) == "" {
		writeProblem(w, http.StatusBadRequest, "name must contain at least one letter or number")
		return false
	}
	return true
}

func validateWorkItem(w http.ResponseWriter, input workItemInput) bool {
	if len(strings.TrimSpace(input.Title)) == 0 || len(input.Title) > 200 {
		writeProblem(w, http.StatusBadRequest, "title must be between 1 and 200 characters")
		return false
	}
	if len(input.AcceptanceNotes) > 10000 {
		writeProblem(w, http.StatusBadRequest, "acceptanceNotes must not exceed 10000 characters")
		return false
	}
	if len(input.LabelIDs) > 20 {
		writeProblem(w, http.StatusBadRequest, "labelIds must not contain more than 20 labels")
		return false
	}
	if _, err := parseOptionalDate(input.DueAt); err != nil {
		writeProblem(w, http.StatusBadRequest, "dueAt must be an RFC3339 timestamp or empty")
		return false
	}
	if len(input.Description) > 10000 {
		writeProblem(w, http.StatusBadRequest, "description must not exceed 10000 characters")
		return false
	}
	if !input.Status.Valid() {
		writeProblem(w, http.StatusBadRequest, "status must be backlog, ready, in_progress, or done")
		return false
	}
	if !input.Priority.Valid() {
		writeProblem(w, http.StatusBadRequest, "priority must be low, medium, high, or urgent")
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeProblem(w, http.StatusBadRequest, "request body must be valid JSON")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "request body must contain one JSON object")
		return false
	}
	return true
}

func handleStoreError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, core.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "resource not found")
	case errors.Is(err, core.ErrConflict):
		writeProblem(w, http.StatusConflict, "resource already exists or references an invalid resource")
	case errors.Is(err, core.ErrResourceNotEmpty):
		writeProblem(w, http.StatusConflict, err.Error())
	case errors.Is(err, core.ErrDeleteSelf), errors.Is(err, core.ErrLastActiveAdmin), errors.Is(err, core.ErrUserOwnsProjects):
		writeProblem(w, http.StatusConflict, err.Error())
	case errors.Is(err, core.ErrOwnerMembershipRequired):
		writeProblem(w, http.StatusConflict, err.Error())
	case errors.Is(err, core.ErrForbidden):
		writeProblem(w, http.StatusForbidden, "organization membership is required")
	default:
		writeProblem(w, http.StatusInternalServerError, "internal server error")
	}
	return true
}

func writeProblem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "detail": detail})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func (s *Server) String() string { return fmt.Sprintf("s2d server at %s", s.publicURL) }
