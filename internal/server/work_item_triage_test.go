package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"s2d/internal/core"
)

func TestWorkItemTriageFilters(t *testing.T) {
	yesterday := time.Date(2026, 10, 7, 23, 59, 0, 0, time.UTC)
	today := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
	tomorrow := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	items := []core.WorkItem{
		{Status: core.WorkItemReady, MilestoneID: "m1", DueAt: &yesterday},
		{Status: core.WorkItemReady, MilestoneID: "m1", DueAt: &today},
		{Status: core.WorkItemDone, MilestoneID: "m1", DueAt: &yesterday},
		{Status: core.WorkItemBacklog, DueAt: &tomorrow},
		{Status: core.WorkItemReady, MilestoneID: "m2"},
	}
	checks := []struct {
		query string
		want  int
		valid bool
	}{
		{"milestone=m1", 3, true},
		{"milestone=none", 1, true},
		{"due=overdue&today=2026-10-08", 1, true},
		{"due=upcoming&today=2026-10-08", 2, true},
		{"due=upcoming&today=2026-10-08&milestone=m1", 1, true},
		{"due=overdue&today=2026-10-08&status=done", 0, true},
		{"due=unknown&today=2026-10-08", 0, false},
		{"due=overdue", 0, false},
		{"due=overdue&today=2026-02-30", 0, false},
	}
	for _, check := range checks {
		t.Run(check.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/work-items?"+check.query, nil)
			got, valid := filterWorkItems(recorder, request, items)
			if valid != check.valid || len(got) != check.want {
				t.Fatalf("valid=%v count=%d, want valid=%v count=%d", valid, len(got), check.valid, check.want)
			}
		})
	}
}

type milestoneCountErrorBackend struct{ authorizedErrorBackend }

func (milestoneCountErrorBackend) ListProjectMilestones(context.Context, string) ([]core.ProjectMilestone, error) {
	return []core.ProjectMilestone{{ID: "m1"}}, nil
}

func TestMilestoneProgressFromCompleteProject(t *testing.T) {
	fixture := newAPIFixture(t)
	base := "/api/v1/projects/" + fixture.projectID
	status, body, _ := perform(t, fixture.app, http.MethodPost, base+"/milestones", map[string]string{"title": "Release"}, fixture.adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("milestone=%d %s", status, body)
	}
	var created struct {
		Milestone core.ProjectMilestone `json:"milestone"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"ready", "in_progress", "done"} {
		status, body, _ = perform(t, fixture.app, http.MethodPost, base+"/work-items", map[string]string{
			"title": state, "status": state, "milestoneId": created.Milestone.ID,
		}, fixture.adminCookie)
		if status != http.StatusCreated {
			t.Fatalf("issue=%d %s", status, body)
		}
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, base+"/milestones", nil, fixture.adminCookie)
	if status != http.StatusOK {
		t.Fatalf("list=%d %s", status, body)
	}
	var listed struct {
		Milestones []core.ProjectMilestone `json:"milestones"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Milestones) != 1 || listed.Milestones[0].OpenCount != 2 || listed.Milestones[0].DoneCount != 1 {
		t.Fatalf("progress=%s", body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, base+"/work-items?milestone="+created.Milestone.ID+"&limit=1", nil, fixture.adminCookie)
	if status != http.StatusOK {
		t.Fatalf("filtered=%d %s", status, body)
	}
	var page struct {
		Items []core.WorkItem `json:"items"`
		Page  pageMetadata    `json:"page"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if page.Page.Total != 3 || len(page.Items) != 1 || page.Page.NextCursor == "" {
		t.Fatalf("page=%s", body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, base+"/work-items?milestone="+created.Milestone.ID+"&limit=1&cursor="+page.Page.NextCursor, nil, fixture.adminCookie)
	if status != http.StatusOK {
		t.Fatalf("next=%d %s", status, body)
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if page.Page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("next=%s", body)
	}
}

func TestMilestoneProgressIssueLoadFailure(t *testing.T) {
	app := &Server{store: milestoneCountErrorBackend{}, logger: discardLogger()}
	recorder := callDirect(app.listProjectMilestones, http.MethodGet, "", map[string]string{"projectID": "p"})
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d", recorder.Code)
	}
}
