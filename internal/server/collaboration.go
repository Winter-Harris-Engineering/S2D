package server

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"s2d/internal/core"
)

var labelColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Server) listProjectLabels(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	labels, err := s.store.ListProjectLabels(r.Context(), project.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": nonNil(labels)})
}

func (s *Server) createProjectLabel(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if !decodeJSON(w, r, &input) || !validateResourceName(w, input.Name) {
		return
	}
	if !labelColorPattern.MatchString(input.Color) {
		writeProblem(w, http.StatusBadRequest, "color must be a six-digit hex color")
		return
	}
	label, err := s.store.CreateProjectLabel(r.Context(), project.ID, input.Name, input.Color)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"label": label})
}

func (s *Server) deleteProjectLabel(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteProjectLabel(r.Context(), project.ID, chi.URLParam(r, "labelID")); handleStoreError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listProjectMilestones(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	milestones, err := s.store.ListProjectMilestones(r.Context(), project.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if len(milestones) > 0 {
		items, err := s.store.ListWorkItemsDetailed(r.Context(), project.ID)
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		indices := make(map[string]int, len(milestones))
		for index := range milestones {
			indices[milestones[index].ID] = index
		}
		for _, item := range items {
			if index, ok := indices[item.MilestoneID]; ok {
				if item.Status == core.WorkItemDone {
					milestones[index].DoneCount++
				} else {
					milestones[index].OpenCount++
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"milestones": nonNil(milestones)})
}

type milestoneInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	DueAt       string `json:"dueAt"`
	Closed      bool   `json:"closed"`
}

func (s *Server) createProjectMilestone(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input milestoneInput
	if !decodeJSON(w, r, &input) || !validateMilestone(w, input) {
		return
	}
	dueAt, _ := parseOptionalDate(input.DueAt)
	milestone, err := s.store.CreateProjectMilestone(r.Context(), project.ID, input.Title, input.Description, dueAt)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"milestone": milestone})
}

func (s *Server) updateProjectMilestone(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input milestoneInput
	if !decodeJSON(w, r, &input) || !validateMilestone(w, input) {
		return
	}
	dueAt, _ := parseOptionalDate(input.DueAt)
	milestone, err := s.store.UpdateProjectMilestone(r.Context(), project.ID, chi.URLParam(r, "milestoneID"), input.Title, input.Description, dueAt, input.Closed)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"milestone": milestone})
}

func (s *Server) deleteProjectMilestone(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteProjectMilestone(r.Context(), project.ID, chi.URLParam(r, "milestoneID")); handleStoreError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateMilestone(w http.ResponseWriter, input milestoneInput) bool {
	if !validateResourceName(w, input.Title) {
		return false
	}
	if len(input.Description) > 2000 {
		writeProblem(w, http.StatusBadRequest, "description must not exceed 2000 characters")
		return false
	}
	if _, err := parseOptionalDate(input.DueAt); err != nil {
		writeProblem(w, http.StatusBadRequest, "dueAt must be an RFC3339 timestamp or empty")
		return false
	}
	return true
}

func (s *Server) listWorkItemComments(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	comments, err := s.store.ListWorkItemComments(r.Context(), project.ID, chi.URLParam(r, "workItemID"))
	if handleStoreError(w, err) {
		return
	}
	for index := range comments {
		comments[index] = s.linkComment(project.ID, comments[index])
	}
	writeJSON(w, http.StatusOK, map[string]any{"comments": nonNil(comments)})
}

func (s *Server) createWorkItemComment(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if len(strings.TrimSpace(input.Body)) == 0 || len(input.Body) > 5000 {
		writeProblem(w, http.StatusBadRequest, "body must be between 1 and 5000 characters")
		return
	}
	comment, err := s.store.CreateWorkItemComment(r.Context(), project.ID, chi.URLParam(r, "workItemID"), currentUser(r).ID, input.Body)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"comment": s.linkComment(project.ID, comment)})
}

func (s *Server) deleteWorkItemComment(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	user := currentUser(r)
	if err := s.store.DeleteWorkItemComment(r.Context(), project.ID, chi.URLParam(r, "workItemID"), chi.URLParam(r, "commentID"), user.ID, user.Role == core.RoleAdmin); handleStoreError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseOptionalDate(value string) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, err
	}
	parsed = parsed.UTC()
	return &parsed, nil
}

func workItemChanges(input workItemInput) core.WorkItemChanges {
	dueAt, _ := parseOptionalDate(input.DueAt)
	return core.WorkItemChanges{Title: input.Title, Description: input.Description, AcceptanceNotes: input.AcceptanceNotes,
		Status: input.Status, Priority: input.Priority, AssigneeID: input.AssigneeID, MilestoneID: input.MilestoneID,
		DueAt: dueAt, LabelIDs: input.LabelIDs}
}
