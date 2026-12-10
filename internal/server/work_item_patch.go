package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"s2d/internal/core"
)

// optional records whether a request set a JSON field. An explicit null sets
// the zero value, as it did when every update replaced the whole issue.
type optional[T any] struct {
	Set   bool
	Value T
}

func (field *optional[T]) UnmarshalJSON(data []byte) error {
	field.Set = true
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	return json.Unmarshal(data, &field.Value)
}

// A PATCH changes only the fields it sends.
type workItemPatchInput struct {
	Title           optional[string]                `json:"title"`
	Description     optional[string]                `json:"description"`
	AcceptanceNotes optional[string]                `json:"acceptanceNotes"`
	DueAt           optional[string]                `json:"dueAt"`
	MilestoneID     optional[string]                `json:"milestoneId"`
	LabelIDs        optional[[]string]              `json:"labelIds"`
	Status          optional[core.WorkItemStatus]   `json:"status"`
	Priority        optional[core.WorkItemPriority] `json:"priority"`
	AssigneeID      optional[string]                `json:"assigneeId"`
	IfVersion       optional[int64]                 `json:"ifVersion"`
}

func (s *Server) updateWorkItem(w http.ResponseWriter, r *http.Request) {
	project, ok := s.authorizedProjectEditor(w, r)
	if !ok {
		return
	}
	var input workItemPatchInput
	if !decodeJSON(w, r, &input) || !validateWorkItemPatch(w, input) {
		return
	}
	item, err := s.store.UpdateWorkItemDetailed(r.Context(), project.ID, chi.URLParam(r, "workItemID"), currentUser(r).ID, workItemPatch(input))
	if errors.Is(err, core.ErrVersionConflict) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		detail := fmt.Sprintf("issue #%d is at version %d, not %d; someone changed it after you read it, so read it again before updating", item.Number, item.Version, input.IfVersion.Value)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": http.StatusConflict, "detail": detail, "item": s.linkIssue(project.ID, item)})
		return
	}
	if handleStoreError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": s.linkIssue(project.ID, item)})
}

// validateWorkItemPatch applies the create and full-update rules to the fields
// a request sends; fields it omits stand in with valid values.
func validateWorkItemPatch(w http.ResponseWriter, input workItemPatchInput) bool {
	if input.IfVersion.Set && input.IfVersion.Value < 1 {
		writeProblem(w, http.StatusBadRequest, "ifVersion must be a positive issue version")
		return false
	}
	probe := workItemInput{Title: "unchanged", Status: core.WorkItemBacklog, Priority: core.WorkItemMedium}
	if input.Title.Set {
		probe.Title = input.Title.Value
	}
	if input.Status.Set {
		probe.Status = input.Status.Value
	}
	if input.Priority.Set {
		probe.Priority = input.Priority.Value
	}
	probe.Description, probe.AcceptanceNotes = input.Description.Value, input.AcceptanceNotes.Value
	probe.DueAt, probe.LabelIDs = input.DueAt.Value, input.LabelIDs.Value
	return validateWorkItem(w, probe)
}

func workItemPatch(input workItemPatchInput) core.WorkItemPatch {
	patch := core.WorkItemPatch{IfVersion: input.IfVersion.Value}
	patch.Title = setValue(input.Title)
	patch.Description = setValue(input.Description)
	patch.AcceptanceNotes = setValue(input.AcceptanceNotes)
	patch.Status = setValue(input.Status)
	patch.Priority = setValue(input.Priority)
	patch.AssigneeID = setValue(input.AssigneeID)
	patch.MilestoneID = setValue(input.MilestoneID)
	if input.DueAt.Set {
		patch.DueAt, _ = parseOptionalDate(input.DueAt.Value)
		patch.ClearDueAt = patch.DueAt == nil
	}
	if input.LabelIDs.Set {
		labels := append([]string{}, input.LabelIDs.Value...)
		patch.LabelIDs = &labels
	}
	return patch
}

func setValue[T any](field optional[T]) *T {
	if !field.Set {
		return nil
	}
	return &field.Value
}
