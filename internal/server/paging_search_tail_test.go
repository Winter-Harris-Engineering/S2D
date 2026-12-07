package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCollectionSearchCallbacksAndPlanningValidation(t *testing.T) {
	fixture := newAPIFixture(t)
	for _, path := range []string{
		"/api/v1/organizations?q=engineering",
		"/api/v1/teams?q=platform",
		"/api/v1/projects?q=planner",
		"/api/v1/organizations/" + fixture.orgID + "/teams?q=platform",
		"/api/v1/organizations/" + fixture.orgID + "/projects?q=planner",
	} {
		status, body, _ := perform(t, fixture.app, http.MethodGet, path, nil, fixture.adminCookie)
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, status, body)
		}
	}
	for _, input := range []workItemInput{
		{Title: "Issue", AcceptanceNotes: strings.Repeat("a", 10001)},
		{Title: "Issue", LabelIDs: make([]string, 21)},
		{Title: "Issue", DueAt: "tomorrow"},
	} {
		recorder := httptest.NewRecorder()
		if validateWorkItem(recorder, input) || recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid work item accepted: %+v", input)
		}
	}
	if values := nonNil[int](nil); values == nil || len(values) != 0 {
		t.Fatalf("nonNil(nil) = %#v", values)
	}
}
