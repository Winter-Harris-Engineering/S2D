package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"s2d/internal/core"
)

func TestWorkItemBrowseFilters(t *testing.T) {
	items := []core.WorkItem{
		{Status: core.WorkItemReady, Priority: core.WorkItemHigh, AssigneeID: "user"},
		{Status: core.WorkItemReady, Priority: core.WorkItemLow},
		{Status: core.WorkItemDone, Priority: core.WorkItemHigh},
	}
	checks := []struct {
		query string
		want  int
		ok    bool
	}{
		{"status=invalid", 0, false},
		{"priority=invalid", 0, false},
		{"status=ready&priority=high", 1, true},
		{"assignee=unassigned", 2, true},
		{"assignee=user", 1, true},
	}
	for _, check := range checks {
		t.Run(check.query, func(t *testing.T) {
			writer := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/work-items?"+check.query, nil)
			got, ok := filterWorkItems(writer, request, items)
			if ok != check.ok || len(got) != check.want {
				t.Fatalf("items=%+v ok=%v", got, ok)
			}
			if !check.ok && writer.Code != http.StatusBadRequest {
				t.Fatalf("status=%d", writer.Code)
			}
		})
	}
}

func TestWorkItemByNumberEndpoint(t *testing.T) {
	fixture := newAPIFixture(t)
	base := "/api/v1/projects/" + fixture.projectID + "/work-items"
	status, body, _ := perform(t, fixture.app, http.MethodPost, base, map[string]string{"title": "Find me", "status": "ready", "priority": "high"}, fixture.adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create=%d %s", status, body)
	}
	checks := []struct {
		path   string
		cookie string
		want   int
	}{
		{base + "/by-number/1", fixture.adminCookie, http.StatusOK},
		{base + "/by-number/0", fixture.adminCookie, http.StatusBadRequest},
		{base + "/by-number/nope", fixture.adminCookie, http.StatusBadRequest},
		{base + "/by-number/999", fixture.adminCookie, http.StatusNotFound},
		{base + "/by-number/1", "", http.StatusUnauthorized},
	}
	for _, check := range checks {
		status, body, _ = perform(t, fixture.app, http.MethodGet, check.path, nil, check.cookie)
		if status != check.want {
			t.Errorf("%s status=%d want=%d body=%s", check.path, status, check.want, body)
		}
	}
	for _, suffix := range []string{"status=ready&priority=high", "assignee=unassigned", "status=bad", "priority=bad"} {
		status, body, _ = perform(t, fixture.app, http.MethodGet, base+"?"+suffix, nil, fixture.adminCookie)
		if suffix == "status=bad" || suffix == "priority=bad" {
			if status != http.StatusBadRequest {
				t.Errorf("%s=%d %s", suffix, status, body)
			}
		} else if status != http.StatusOK || !bytes.Contains(body, []byte(`"total":1`)) {
			t.Errorf("%s=%d %s", suffix, status, body)
		}
	}
}
