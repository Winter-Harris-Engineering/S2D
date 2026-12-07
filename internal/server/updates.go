package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
	"s2d/internal/releases"
)

// Automatic checks start a minute after the server, then poll hourly and
// contact the release source once a day.
const (
	updateCheckDelay    = time.Minute
	updateCheckPoll     = time.Hour
	updateCheckInterval = 24 * time.Hour
)

// updateState holds the latest check result in memory. Applying an update is a
// host operation, so the server never needs access to Docker.
type updateState struct {
	check sync.Mutex // serializes checks
	mu    sync.Mutex // guards the fields below
	// repository is the release source the result describes.
	repository  string
	lastChecked time.Time
	release     *releases.Release
	failure     string
}

type updateStatus struct {
	CurrentVersion    string     `json:"currentVersion"`
	Repository        string     `json:"repository"`
	DefaultRepository string     `json:"defaultRepository"`
	AutomaticChecks   bool       `json:"automaticChecks"`
	TokenConfigured   bool       `json:"tokenConfigured"`
	LastChecked       *time.Time `json:"lastChecked"`
	LatestVersion     *string    `json:"latestVersion"`
	UpdateAvailable   bool       `json:"updateAvailable"`
	ReleaseURL        *string    `json:"releaseUrl"`
	Error             *string    `json:"error"`
}

func (s *Server) status(settings core.UpdateSettings) updateStatus {
	status := updateStatus{CurrentVersion: core.Version, Repository: settings.Repository, DefaultRepository: core.DefaultReleaseRepository, AutomaticChecks: settings.AutomaticChecks, TokenConfigured: len(settings.Token) > 0}
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	// A result for a previously selected repository no longer applies.
	if s.updates.repository != settings.Repository || s.updates.lastChecked.IsZero() {
		return status
	}
	checked := s.updates.lastChecked.UTC()
	status.LastChecked = &checked
	if s.updates.release != nil {
		release := *s.updates.release
		status.LatestVersion = &release.Version
		status.UpdateAvailable = releases.CompareVersions(release.Version, core.Version) > 0
		if release.URL != "" {
			status.ReleaseURL = &release.URL
		}
	}
	if s.updates.failure != "" {
		failure := s.updates.failure
		status.Error = &failure
	}
	return status
}

func (s *Server) updatesStatus(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.UpdateSettings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.status(settings))
}

func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.UpdateSettings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.runUpdateCheck(r.Context(), settings)
	writeJSON(w, http.StatusOK, s.status(settings))
}

// runUpdateCheck records the newest server release of the configured
// repository. CLI releases are not server updates.
func (s *Server) runUpdateCheck(ctx context.Context, settings core.UpdateSettings) error {
	s.updates.check.Lock()
	defer s.updates.check.Unlock()
	source, client, err := releases.Open(settings, s.ssoKeyPath, s.releaseHTTP)
	var release releases.Release
	if err == nil {
		release, err = client.Newest(ctx, source)
	}
	s.updates.mu.Lock()
	defer s.updates.mu.Unlock()
	s.updates.repository, s.updates.lastChecked = settings.Repository, time.Now()
	s.updates.release, s.updates.failure = nil, ""
	if err != nil {
		s.updates.failure = err.Error()
		return err
	}
	s.updates.release = &release
	return nil
}

func (s *Server) saveUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Repository      string `json:"repository"`
		AutomaticChecks bool   `json:"automaticChecks"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	source, err := releases.ParseSource(input.Repository)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	settings, err := s.store.UpdateSettings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// A saved token is only ever sent to the host it was saved for.
	if previous, err := releases.ParseSource(settings.Repository); err != nil || previous.Origin != source.Origin {
		settings.Token = nil
	}
	settings.Repository, settings.AutomaticChecks = source.Repository, input.AutomaticChecks
	if err := s.store.SaveUpdateSettings(r.Context(), settings); err != nil {
		s.internalError(w, r, err)
		return
	}
	checks := "off"
	if settings.AutomaticChecks {
		checks = "on"
	}
	s.recordAudit(r, "updates.settings_updated", "updates", "release-source", "Release source", "Set the release repository to "+settings.Repository+" with automatic checks "+checks)
	writeJSON(w, http.StatusOK, s.status(settings))
}

func (s *Server) saveUpdateToken(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	token := strings.TrimSpace(input.Token)
	if token == "" || len(token) > 1024 || strings.ContainsAny(token, " \t\r\n") {
		writeProblem(w, http.StatusBadRequest, "enter an access token of up to 1024 characters without spaces")
		return
	}
	settings, err := s.store.UpdateSettings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	source, err := releases.ParseSource(settings.Repository)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if settings.Token, err = appauth.EncryptSSOSecret(s.ssoKeyPath, token, releases.TokenContext(source)); err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := s.store.SaveUpdateSettings(r.Context(), settings); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "updates.token_saved", "updates", "release-source", "Release source", "Saved an access token for "+source.Origin)
	writeJSON(w, http.StatusOK, s.status(settings))
}

func (s *Server) removeUpdateToken(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.UpdateSettings(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	settings.Token = nil
	if err := s.store.SaveUpdateSettings(r.Context(), settings); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.recordAudit(r, "updates.token_removed", "updates", "release-source", "Release source", "Removed the release source access token")
	writeJSON(w, http.StatusOK, s.status(settings))
}

// runAutomaticUpdateChecks checks the release source once a day while automatic
// checks are enabled, until ctx is canceled.
func (s *Server) runAutomaticUpdateChecks(ctx context.Context, delay, poll time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.automaticUpdateCheck(ctx)
		timer.Reset(poll)
	}
}

func (s *Server) automaticUpdateCheck(ctx context.Context) {
	settings, err := s.store.UpdateSettings(ctx)
	if err != nil {
		s.logger.Error("update settings unavailable", "error_type", fmt.Sprintf("%T", err))
		return
	}
	s.updates.mu.Lock()
	due := s.updates.repository != settings.Repository || time.Since(s.updates.lastChecked) >= updateCheckInterval
	s.updates.mu.Unlock()
	if !settings.AutomaticChecks || !due {
		return
	}
	if err := s.runUpdateCheck(ctx, settings); err != nil {
		s.logger.Warn("update check failed", "repository", settings.Repository, "error", err.Error())
		return
	}
	status := s.status(settings)
	s.logger.Info("update check completed", "repository", settings.Repository, "latest_version", *status.LatestVersion, "update_available", status.UpdateAvailable)
}
