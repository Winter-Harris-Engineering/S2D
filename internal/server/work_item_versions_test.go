package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"s2d/internal/core"
)

type issueAPI struct {
	apiFixture
	t                         *testing.T
	labelID, otherLabelID     string
	milestoneID, otherMilesID string
}

func newIssueAPI(t *testing.T) issueAPI {
	t.Helper()
	api := issueAPI{apiFixture: newAPIFixture(t), t: t}
	api.expect(http.MethodPut, "/members/"+api.userID, map[string]string{"role": "editor"}, http.StatusNoContent)
	var label struct{ Label core.ProjectLabel }
	api.decode(api.expect(http.MethodPost, "/labels", map[string]string{"name": "Backend", "color": "#3366cc"}, http.StatusCreated), &label)
	api.labelID = label.Label.ID
	api.decode(api.expect(http.MethodPost, "/labels", map[string]string{"name": "Docs", "color": "#7950f2"}, http.StatusCreated), &label)
	api.otherLabelID = label.Label.ID
	var milestone struct{ Milestone core.ProjectMilestone }
	api.decode(api.expect(http.MethodPost, "/milestones", map[string]string{"title": "Beta"}, http.StatusCreated), &milestone)
	api.milestoneID = milestone.Milestone.ID
	api.decode(api.expect(http.MethodPost, "/milestones", map[string]string{"title": "Release"}, http.StatusCreated), &milestone)
	api.otherMilesID = milestone.Milestone.ID
	return api
}

// expect sends a project-relative request as the administrator.
func (api issueAPI) expect(method, path string, body any, want int) []byte {
	api.t.Helper()
	status, response, _ := perform(api.t, api.app, method, "/api/v1/projects/"+api.projectID+path, body, api.adminCookie)
	if status != want {
		api.t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, response)
	}
	return response
}

func (api issueAPI) decode(data []byte, target any) {
	api.t.Helper()
	if err := json.Unmarshal(data, target); err != nil {
		api.t.Fatalf("decode %s: %v", data, err)
	}
}

func (api issueAPI) item(data []byte) core.WorkItem {
	api.t.Helper()
	var result struct{ Item core.WorkItem }
	api.decode(data, &result)
	return result.Item
}

func (api issueAPI) create() core.WorkItem {
	api.t.Helper()
	return api.item(api.expect(http.MethodPost, "/work-items", map[string]any{
		"title": "Ship it", "description": "Original description", "acceptanceNotes": "Tests pass", "status": "ready", "priority": "high",
		"assigneeId": api.userID, "milestoneId": api.milestoneID, "labelIds": []string{api.labelID}, "dueAt": "2026-11-01T12:00:00Z",
	}, http.StatusCreated))
}

func (api issueAPI) patch(itemID string, body any, want int) []byte {
	api.t.Helper()
	return api.expect(http.MethodPatch, "/work-items/"+itemID, body, want)
}

func (api issueAPI) activity(itemID string) int {
	api.t.Helper()
	var result struct{ Activity []core.WorkItemActivity }
	api.decode(api.expect(http.MethodGet, "/work-items/"+itemID+"/activity", nil, http.StatusOK), &result)
	return len(result.Activity)
}

func TestIssuePatchChangesOnlyTheFieldsItSends(t *testing.T) {
	api := newIssueAPI(t)
	created := api.create()
	if created.Version != 1 || created.Milestone == nil || created.Milestone.Title != "Beta" || created.Assignee == nil || created.Assignee.Email != "user@example.com" {
		t.Fatalf("created issue = %+v", created)
	}
	updated := api.item(api.patch(created.ID, map[string]string{"status": "done"}, http.StatusOK))
	if updated.Status != core.WorkItemDone || updated.Version != 2 || updated.Title != created.Title || updated.Description != created.Description ||
		updated.AcceptanceNotes != created.AcceptanceNotes || updated.AssigneeID != created.AssigneeID || updated.MilestoneID != created.MilestoneID ||
		len(updated.Labels) != 1 || updated.DueAt == nil || !updated.DueAt.Equal(*created.DueAt) || updated.Priority != created.Priority {
		t.Fatalf("status-only patch = %+v", updated)
	}
	// A request that changes nothing leaves the issue, its version, and its activity alone.
	if same := api.item(api.patch(created.ID, map[string]string{"status": "done"}, http.StatusOK)); same.Version != 2 {
		t.Fatalf("unchanged patch = %+v", same)
	}
	if same := api.item(api.patch(created.ID, map[string]any{}, http.StatusOK)); same.Version != 2 || api.activity(created.ID) != 2 {
		t.Fatalf("empty patch = %+v", same)
	}
	// A client that sends every field still replaces the issue.
	full := api.item(api.patch(created.ID, map[string]any{
		"title": "Replaced", "description": "", "acceptanceNotes": "", "status": "backlog", "priority": "low",
		"assigneeId": "", "milestoneId": api.otherMilesID, "labelIds": []string{api.otherLabelID, api.labelID}, "dueAt": "",
	}, http.StatusOK))
	if full.Title != "Replaced" || full.Description != "" || full.AcceptanceNotes != "" || full.Status != core.WorkItemBacklog ||
		full.Priority != core.WorkItemLow || full.Assignee != nil || full.Milestone.Title != "Release" || len(full.Labels) != 2 || full.DueAt != nil || full.Version != 3 {
		t.Fatalf("full patch = %+v", full)
	}
	// An explicit null clears an optional field, as it did before partial updates.
	cleared := api.item(api.patch(created.ID, map[string]any{"milestoneId": nil, "labelIds": nil, "assigneeId": api.userID, "dueAt": "2026-12-01T12:00:00Z"}, http.StatusOK))
	if cleared.MilestoneID != "" || len(cleared.Labels) != 0 || cleared.AssigneeID != api.userID || cleared.DueAt == nil || cleared.Version != 4 {
		t.Fatalf("null patch = %+v", cleared)
	}
	if api.activity(created.ID) != 4 {
		t.Fatalf("activity entries = %d, want 4", api.activity(created.ID))
	}
}

func TestIssuePatchValidatesTheFieldsItSends(t *testing.T) {
	api := newIssueAPI(t)
	item := api.create()
	for _, check := range []struct {
		body   any
		status int
		detail string
	}{
		{map[string]any{"title": ""}, 400, "title must be between 1 and 200 characters"},
		{map[string]any{"title": nil}, 400, "title must be between 1 and 200 characters"},
		{map[string]any{"status": "closed"}, 400, "status must be backlog"},
		{map[string]any{"priority": "critical"}, 400, "priority must be low"},
		{map[string]any{"description": strings.Repeat("x", 10001)}, 400, "description must not exceed"},
		{map[string]any{"acceptanceNotes": strings.Repeat("x", 10001)}, 400, "acceptanceNotes must not exceed"},
		{map[string]any{"dueAt": "tomorrow"}, 400, "dueAt must be"},
		{map[string]any{"labelIds": make([]string, 21)}, 400, "labelIds must not contain"},
		{map[string]any{"ifVersion": 0}, 400, "ifVersion must be a positive"},
		{map[string]any{"ifVersion": nil}, 400, "ifVersion must be a positive"},
		{map[string]any{"ifVersion": "1"}, 400, "valid JSON"},
		{map[string]any{"slug": "unknown"}, 400, "valid JSON"},
		{map[string]any{"assigneeId": api.secondUserID}, 400, "assignee must be an active project member"},
		{map[string]any{"milestoneId": "missing"}, 409, "invalid resource"},
		{map[string]any{"labelIds": []string{"missing"}}, 409, "invalid resource"},
	} {
		response := api.patch(item.ID, check.body, check.status)
		if !strings.Contains(string(response), check.detail) {
			t.Errorf("PATCH %v = %s, want %q", check.body, response, check.detail)
		}
	}
	if current := api.item(api.expect(http.MethodGet, "/work-items/by-number/1", nil, http.StatusOK)); current.Version != 1 {
		t.Fatalf("a rejected patch changed the issue: %+v", current)
	}
	// Creating with an ineligible assignee is a client error too.
	if response := api.expect(http.MethodPost, "/work-items", map[string]any{"title": "Assigned elsewhere", "assigneeId": api.secondUserID}, http.StatusBadRequest); !strings.Contains(string(response), "active project member") {
		t.Fatalf("create with ineligible assignee = %s", response)
	}
}

func TestConditionalIssuePatch(t *testing.T) {
	api := newIssueAPI(t)
	item := api.create()
	updated := api.item(api.patch(item.ID, map[string]any{"title": "Read at version 1", "ifVersion": 1}, http.StatusOK))
	if updated.Version != 2 {
		t.Fatalf("conditional patch = %+v", updated)
	}
	response := api.patch(item.ID, map[string]any{"description": "Stale rewrite", "ifVersion": 1}, http.StatusConflict)
	var conflict struct {
		Status int           `json:"status"`
		Detail string        `json:"detail"`
		Item   core.WorkItem `json:"item"`
	}
	api.decode(response, &conflict)
	if conflict.Status != 409 || conflict.Item.Version != 2 || conflict.Item.Description != "Original description" || conflict.Item.Title != "Read at version 1" ||
		!strings.Contains(conflict.Detail, "issue #1 is at version 2, not 1") || conflict.Item.Milestone == nil {
		t.Fatalf("conflict = %s", response)
	}
	if api.activity(item.ID) != 2 {
		t.Fatal("a stale conditional patch wrote activity")
	}
	status, _, _ := perform(t, api.app, http.MethodPatch, "/api/v1/projects/"+api.projectID+"/work-items/"+item.ID, map[string]any{"ifVersion": 1}, api.adminCookie)
	if status != http.StatusConflict {
		t.Fatalf("stale empty patch = %d", status)
	}
	api.patch("missing", map[string]any{"ifVersion": 1}, http.StatusNotFound)
}

func TestIssueListFiltersByLabelAndRefusesUnknownParameters(t *testing.T) {
	api := newIssueAPI(t)
	labeled := api.create()
	unlabeled := api.item(api.expect(http.MethodPost, "/work-items", map[string]any{"title": "No labels"}, http.StatusCreated))
	list := func(query string) []core.WorkItem {
		t.Helper()
		var result struct{ Items []core.WorkItem }
		api.decode(api.expect(http.MethodGet, "/work-items?"+query, nil, http.StatusOK), &result)
		return result.Items
	}
	if items := list("label=" + url.QueryEscape(api.labelID)); len(items) != 1 || items[0].ID != labeled.ID {
		t.Fatalf("label filter = %+v", items)
	}
	if items := list("label=none"); len(items) != 1 || items[0].ID != unlabeled.ID {
		t.Fatalf("label=none = %+v", items)
	}
	if items := list("label=" + api.otherLabelID); len(items) != 0 {
		t.Fatalf("unused label filter = %+v", items)
	}
	if items := list("label=" + api.labelID + "&status=ready&priority=high&milestone=" + api.milestoneID + "&assignee=" + api.userID + "&q=ship&limit=10"); len(items) != 1 {
		t.Fatalf("combined filters = %+v", items)
	}
	items := list("")
	if len(items) != 2 || items[1].Milestone == nil || items[1].Assignee == nil || items[0].Milestone != nil || items[0].Assignee != nil {
		t.Fatalf("listed summaries = %+v", items)
	}
	for _, query := range []string{"labels=" + api.labelID, "label=x&sort=title&zzz=1", "Status=ready"} {
		response := api.expect(http.MethodGet, "/work-items?"+query, nil, http.StatusBadRequest)
		name := strings.Split(strings.Split(query, "=")[0], "&")[0]
		if query == "label=x&sort=title&zzz=1" {
			name = "sort"
		}
		if !strings.Contains(string(response), `unknown query parameter \"`+name+`\"`) {
			t.Errorf("GET ?%s = %s", query, response)
		}
	}
}
