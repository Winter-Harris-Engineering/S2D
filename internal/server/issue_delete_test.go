package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"s2d/internal/core"
)

func TestDeleteIssueByNumberAuthorizationAndHistory(t *testing.T) {
	fixture := newAPIFixture(t)
	base := "/api/v1/projects/" + fixture.projectID + "/work-items"
	for _, title := range []string{"Retire this", "Keep this"} {
		status, body, _ := perform(t, fixture.app, http.MethodPost, base, map[string]string{"title": title, "status": "ready", "priority": "medium"}, fixture.adminCookie)
		if status != http.StatusCreated {
			t.Fatalf("create=%d %s", status, body)
		}
	}
	path := base + "/by-number/1"
	for _, check := range []struct {
		path   string
		cookie string
		want   int
	}{
		{path, "", http.StatusUnauthorized},
		{base + "/by-number/0", fixture.adminCookie, http.StatusBadRequest},
		{base + "/by-number/nope", fixture.adminCookie, http.StatusBadRequest},
		{base + "/by-number/999", fixture.adminCookie, http.StatusNotFound},
		{path, fixture.userCookie, http.StatusNotFound},
	} {
		status, body, _ := perform(t, fixture.app, http.MethodDelete, check.path, nil, check.cookie)
		if status != check.want {
			t.Errorf("delete %s=%d, want %d: %s", check.path, status, check.want, body)
		}
	}
	grant := "/api/v1/projects/" + fixture.projectID + "/members/" + fixture.userID
	status, body, _ := perform(t, fixture.app, http.MethodPut, grant, map[string]string{"role": "viewer"}, fixture.adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("viewer grant=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodDelete, path, nil, fixture.userCookie)
	if status != http.StatusForbidden {
		t.Fatalf("viewer delete=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodPut, grant, map[string]string{"role": "editor"}, fixture.adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("editor grant=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodDelete, path, nil, fixture.userCookie)
	if status != http.StatusNoContent {
		t.Fatalf("editor delete=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, path, nil, fixture.adminCookie)
	if status != http.StatusNotFound {
		t.Fatalf("deleted issue lookup=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, base+"/by-number/2", nil, fixture.adminCookie)
	if status != http.StatusOK || !strings.Contains(string(body), "Keep this") {
		t.Fatalf("retained issue lookup=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, "/api/v1/admin/audit", nil, fixture.adminCookie)
	if status != http.StatusOK || !strings.Contains(string(body), "work_item.deleted") {
		t.Fatalf("deletion audit=%d %s", status, body)
	}
}

type deleteIssueFaultBackend struct {
	authorizedErrorBackend
	lookupError error
	deleteError error
}

func (backend deleteIssueFaultBackend) WorkItemByNumber(context.Context, string, int64) (core.WorkItem, error) {
	return core.WorkItem{ID: "i", Number: 1, Title: "Issue"}, backend.lookupError
}

func (backend deleteIssueFaultBackend) DeleteWorkItem(context.Context, string, string) error {
	return backend.deleteError
}

func TestDeleteIssueByNumberStoreFailures(t *testing.T) {
	for _, backend := range []deleteIssueFaultBackend{
		{lookupError: errors.New("lookup failed")},
		{deleteError: errors.New("delete failed")},
	} {
		server := &Server{store: backend, logger: discardLogger()}
		request := directRequest(http.MethodDelete, "", core.User{ID: "admin", Role: core.RoleAdmin}, map[string]string{"projectID": "p", "number": "1"})
		writer := httptest.NewRecorder()
		server.deleteWorkItemByNumber(writer, request)
		if writer.Code != http.StatusInternalServerError {
			t.Fatalf("store failure status=%d body=%s", writer.Code, writer.Body.String())
		}
	}
}

func TestDeleteIssueAuditTarget(t *testing.T) {
	fixture := newAPIFixture(t)
	base := "/api/v1/projects/" + fixture.projectID + "/work-items"
	status, body, _ := perform(t, fixture.app, http.MethodPost, base, map[string]string{"title": "Named issue"}, fixture.adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodDelete, base+"/by-number/1", nil, fixture.adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, "/api/v1/admin/audit", nil, fixture.adminCookie)
	var result struct {
		Events []core.AuditEvent `json:"events"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &result) != nil {
		t.Fatalf("audit=%d %s", status, body)
	}
	for _, event := range result.Events {
		if event.Action == "work_item.deleted" {
			if event.TargetName != "#1 Named issue" {
				t.Fatalf("audit target=%q", event.TargetName)
			}
			return
		}
	}
	t.Fatal("deletion audit event was not found")
}
