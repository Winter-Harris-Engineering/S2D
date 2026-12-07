package server

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"s2d/internal/core"
)

func (s *Server) getWorkItemByNumber(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProject(w, r, false)
	if !ok {
		return
	}
	number, err := strconv.ParseInt(chi.URLParam(r, "number"), 10, 64)
	if err != nil || number < 1 {
		writeProblem(w, http.StatusBadRequest, "issue number must be positive")
		return
	}
	item, err := s.store.WorkItemByNumber(r.Context(), project.ID, number)
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) deleteWorkItemByNumber(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	number, err := strconv.ParseInt(chi.URLParam(r, "number"), 10, 64)
	if err != nil || number < 1 {
		writeProblem(w, http.StatusBadRequest, "issue number must be positive")
		return
	}
	item, err := s.store.WorkItemByNumber(r.Context(), project.ID, number)
	if handleStoreError(w, err) {
		return
	}
	if handleStoreError(w, s.store.DeleteWorkItem(r.Context(), project.ID, item.ID)) {
		return
	}
	s.recordAudit(r, "work_item.deleted", "work_item", item.ID, fmt.Sprintf("#%d %s", item.Number, item.Title), "Deleted the issue, discussion, and activity")
	w.WriteHeader(http.StatusNoContent)
}

func filterWorkItems(w http.ResponseWriter, r *http.Request, items []core.WorkItem) ([]core.WorkItem, bool) {
	status := core.WorkItemStatus(r.URL.Query().Get("status"))
	priority := core.WorkItemPriority(r.URL.Query().Get("priority"))
	assignee := r.URL.Query().Get("assignee")
	milestone := r.URL.Query().Get("milestone")
	due := r.URL.Query().Get("due")
	if status != "" && !status.Valid() {
		writeProblem(w, http.StatusBadRequest, "status is invalid")
		return nil, false
	}
	if priority != "" && !priority.Valid() {
		writeProblem(w, http.StatusBadRequest, "priority is invalid")
		return nil, false
	}
	if due != "" && due != "overdue" && due != "upcoming" {
		writeProblem(w, http.StatusBadRequest, "due is invalid")
		return nil, false
	}
	today := r.URL.Query().Get("today")
	if due != "" {
		parsed, err := time.Parse("2006-01-02", today)
		if err != nil || parsed.Format("2006-01-02") != today {
			writeProblem(w, http.StatusBadRequest, "today must be YYYY-MM-DD when filtering due dates")
			return nil, false
		}
	}
	filtered := make([]core.WorkItem, 0, len(items))
	for _, item := range items {
		if status != "" && item.Status != status || priority != "" && item.Priority != priority {
			continue
		}
		if assignee != "" && (assignee == "unassigned" && item.AssigneeID != "" || assignee != "unassigned" && item.AssigneeID != assignee) {
			continue
		}
		if milestone != "" && (milestone == "none" && item.MilestoneID != "" || milestone != "none" && item.MilestoneID != milestone) {
			continue
		}
		if due != "" {
			if item.Status == core.WorkItemDone || item.DueAt == nil {
				continue
			}
			date := item.DueAt.UTC().Format("2006-01-02")
			if due == "overdue" && date >= today || due == "upcoming" && date < today {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered, true
}
