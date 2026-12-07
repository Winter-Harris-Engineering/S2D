package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

func (s *Server) readiness(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ready(r.Context()); err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "database is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "service": "s2d"})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteUser(r.Context(), chi.URLParam(r, "userID"), currentUser(r).ID); handleStoreError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	targetID := chi.URLParam(r, "userID")
	if targetID == currentUser(r).ID {
		writeProblem(w, http.StatusConflict, "use account settings to change your own password")
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := appauth.ValidatePassword(input.Password); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := hashPassword(input.Password)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := s.store.UserByID(r.Context(), targetID)
	if handleStoreError(w, err) {
		return
	}
	if err := s.store.ResetUserPassword(r.Context(), targetID, hash); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "user.password_reset", "user", target.ID, target.DisplayName, "Revoked all active sessions")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteOrganization(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "organizationID")
	organization, err := s.store.OrganizationForUser(r.Context(), id, currentUser(r).ID, true)
	if handleStoreError(w, err) {
		return
	}
	if err := s.store.DeleteOrganization(r.Context(), id); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "organization.deleted", "organization", id, organization.Name, "Deleted an empty organization")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteTeam(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "teamID")
	name := id
	teams, err := s.store.ListTeams(r.Context(), currentUser(r).ID, true)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	for _, team := range teams {
		if team.ID == id {
			name = team.Name
			break
		}
	}
	if err := s.store.DeleteTeam(r.Context(), id); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "team.deleted", "team", id, name, "Removed memberships and project grants")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, true)
	if !ok {
		return
	}
	if err := s.store.DeleteProject(r.Context(), project.ID); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.deleted", "project", project.ID, project.Name, "Deleted the project and its planning data")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) transferProjectOwner(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, true)
	if !ok {
		return
	}
	targetID := chi.URLParam(r, "userID")
	target, err := s.store.UserByID(r.Context(), targetID)
	if handleStoreError(w, err) {
		return
	}
	if err := s.store.TransferProjectOwner(r.Context(), project.ID, targetID); handleStoreError(w, err) {
		return
	}
	s.recordAudit(r, "project.owner_transferred", "project", project.ID, project.Name, fmt.Sprintf("Transferred ownership to %s", target.DisplayName))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListAudit(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writePage(w, r, "events", events, func(event core.AuditEvent) string {
		actor := "system"
		if event.Actor != nil {
			actor = event.Actor.DisplayName + " " + event.Actor.Email
		}
		return strings.Join([]string{actor, event.Action, event.TargetType, event.TargetName, event.Detail}, " ")
	})
}

func (s *Server) recordAudit(r *http.Request, action, targetType, targetID, targetName, detail string) {
	s.recordAuditForActor(r, currentUser(r).ID, action, targetType, targetID, targetName, detail)
}

func (s *Server) recordAuditForActor(r *http.Request, actorID, action, targetType, targetID, targetName, detail string) {
	if err := s.store.RecordAudit(r.Context(), actorID, action, targetType, targetID, targetName, detail); err != nil {
		s.logger.Error("audit event failed", "error_type", fmt.Sprintf("%T", err), "action", action,
			"target_type", targetType, "request_id", middleware.GetReqID(r.Context()))
	}
}
