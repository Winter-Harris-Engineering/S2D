package server

import (
	"net/http"
	"testing"
)

func TestWorkItemByNumberRejectsNonMember(t *testing.T) {
	fixture := newAPIFixture(t)
	status, body, _ := perform(t, fixture.app, http.MethodPost, "/api/v1/admin/users", map[string]string{
		"displayName": "Outsider", "email": "outsider@example.com", "password": "another secure password", "role": "user",
	}, fixture.adminCookie)
	if status != http.StatusCreated {
		t.Fatalf("create outsider=%d %s", status, body)
	}
	status, body, cookie := perform(t, fixture.app, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "outsider@example.com", "password": "another secure password",
	}, "")
	if status != http.StatusOK {
		t.Fatalf("login outsider=%d %s", status, body)
	}
	status, body, _ = perform(t, fixture.app, http.MethodGet, "/api/v1/projects/"+fixture.projectID+"/work-items/by-number/1", nil, cookie)
	if status != http.StatusNotFound {
		t.Fatalf("outside lookup=%d %s", status, body)
	}
}
