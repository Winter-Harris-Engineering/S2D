package server

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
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
	writeJSON(w, http.StatusOK, map[string]any{"item": s.linkIssue(project.ID, item)})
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

// workItemListParameters are the query parameters the work-item list accepts.
var workItemListParameters = []string{"q", "limit", "cursor", "status", "priority", "assignee", "milestone", "label", "due", "today"}

// knownWorkItemParameters refuses a parameter the list does not recognize, so a
// misspelled or unsupported filter cannot silently return every issue.
func knownWorkItemParameters(w http.ResponseWriter, r *http.Request) bool {
	var unknown []string
	for name := range r.URL.Query() {
		if !slices.Contains(workItemListParameters, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return true
	}
	slices.Sort(unknown)
	writeProblem(w, http.StatusBadRequest, fmt.Sprintf("unknown query parameter %q; the work-item list accepts %s", unknown[0], strings.Join(workItemListParameters, ", ")))
	return false
}

func filterWorkItems(w http.ResponseWriter, r *http.Request, items []core.WorkItem) ([]core.WorkItem, bool) {
	status := core.WorkItemStatus(r.URL.Query().Get("status"))
	priority := core.WorkItemPriority(r.URL.Query().Get("priority"))
	assignee := r.URL.Query().Get("assignee")
	milestone := r.URL.Query().Get("milestone")
	label := r.URL.Query().Get("label")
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
		if label != "" && (label == "none" && len(item.Labels) != 0 || label != "none" && !hasLabel(item, label)) {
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

func hasLabel(item core.WorkItem, labelID string) bool {
	return slices.ContainsFunc(item.Labels, func(label core.ProjectLabel) bool { return label.ID == labelID })
}
