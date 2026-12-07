package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCollaborationLifecycleRecoveryAuditAndPaging(t *testing.T) {
	app := testApp(t)
	status, _, adminCookie := perform(t, app, http.MethodPost, "/api/v1/setup", map[string]any{
		"setupToken": testSetupToken, "displayName": "Breakglass Admin", "email": "admin@example.com", "password": "correct horse battery staple",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("bootstrap status = %d", status)
	}
	_, adminBody, _ := perform(t, app, http.MethodGet, "/api/v1/me", nil, adminCookie)
	var adminIdentity struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(adminBody, &adminIdentity); err != nil {
		t.Fatal(err)
	}
	for _, user := range []map[string]any{
		{"displayName": "Original Owner", "email": "owner@example.com", "password": "another secure password", "role": "user"},
		{"displayName": "New Owner", "email": "new@example.com", "password": "another secure password", "role": "user"},
	} {
		status, body, _ := perform(t, app, http.MethodPost, "/api/v1/admin/users", user, adminCookie)
		if status != http.StatusCreated {
			t.Fatalf("create user status = %d, body = %s", status, body)
		}
	}
	status, body, _ := perform(t, app, http.MethodGet, "/api/v1/admin/users?limit=1", nil, adminCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"nextCursor"`)) {
		t.Fatalf("paged users status = %d, body = %s", status, body)
	}
	var users struct {
		Users []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"users"`
	}
	_, allUsers, _ := perform(t, app, http.MethodGet, "/api/v1/admin/users?limit=100&q=owner", nil, adminCookie)
	if err := json.Unmarshal(allUsers, &users); err != nil || len(users.Users) != 2 {
		t.Fatalf("search users = %s, err = %v", allUsers, err)
	}
	ids := map[string]string{}
	for _, user := range users.Users {
		ids[user.Email] = user.ID
	}

	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/organizations", map[string]string{"name": "Engineering"}, adminCookie)
	var organization struct {
		Organization struct {
			ID string `json:"id"`
		} `json:"organization"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &organization) != nil {
		t.Fatalf("create organization status = %d, body = %s", status, body)
	}
	orgID := organization.Organization.ID
	for _, id := range ids {
		status, body, _ = perform(t, app, http.MethodPut, "/api/v1/admin/organizations/"+orgID+"/members/"+id, nil, adminCookie)
		if status != http.StatusNoContent {
			t.Fatalf("add org member status = %d, body = %s", status, body)
		}
	}

	_, _, ownerCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "owner@example.com", "password": "another secure password"}, "")
	_, _, newOwnerCookie := perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "new@example.com", "password": "another secure password"}, "")
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects", map[string]string{"organizationId": orgID, "name": "Delivery", "description": "Plan releases"}, ownerCookie)
	var project struct {
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &project) != nil {
		t.Fatalf("create project status = %d, body = %s", status, body)
	}
	projectID := project.Project.ID

	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectID+"/labels", map[string]string{"name": "Bug", "color": "red"}, ownerCookie)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid label status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectID+"/labels", map[string]string{"name": "Feature", "color": "#3366CC"}, ownerCookie)
	var label struct {
		Label struct {
			ID string `json:"id"`
		} `json:"label"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &label) != nil {
		t.Fatalf("create label status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectID+"/labels", nil, ownerCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte("Feature")) {
		t.Fatalf("list labels status = %d, body = %s", status, body)
	}

	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectID+"/milestones", map[string]any{"title": "Version One", "description": "First release", "dueAt": "2026-10-01T12:00:00Z"}, ownerCookie)
	var milestone struct {
		Milestone struct {
			ID string `json:"id"`
		} `json:"milestone"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &milestone) != nil {
		t.Fatalf("create milestone status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodPatch, "/api/v1/projects/"+projectID+"/milestones/"+milestone.Milestone.ID, map[string]any{"title": "Version 1", "description": "First release", "dueAt": "", "closed": true}, ownerCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"closed":true`)) {
		t.Fatalf("update milestone status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectID+"/milestones", nil, ownerCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte("Version 1")) {
		t.Fatalf("list milestones status = %d, body = %s", status, body)
	}

	itemInput := map[string]any{"title": "Ship collaboration", "description": "Detailed issue", "acceptanceNotes": "Comments and planning metadata work", "status": "ready", "priority": "high", "assigneeId": ids["owner@example.com"], "dueAt": "2026-10-02T12:00:00Z", "milestoneId": milestone.Milestone.ID, "labelIds": []string{label.Label.ID}}
	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/projects/"+projectID+"/work-items", itemInput, ownerCookie)
	var item struct {
		Item struct {
			ID string `json:"id"`
		} `json:"item"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &item) != nil || !bytes.Contains(body, []byte("acceptanceNotes")) {
		t.Fatalf("create detailed item status = %d, body = %s", status, body)
	}
	itemID := item.Item.ID
	status, body, _ = perform(t, app, http.MethodGet, "/api/v1/projects/"+projectID+"/work-items?q=collaboration&limit=1", nil, ownerCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte("Ship collaboration")) || !bytes.Contains(body, []byte(`"total":1`)) {
		t.Fatalf("search work items status = %d, body = %s", status, body)
	}
	for _, path := range []string{
		"/api/v1/projects/" + projectID + "/work-items?limit=0",
		"/api/v1/projects/" + projectID + "/work-items?cursor=invalid",
		"/api/v1/projects/" + projectID + "/work-items?q=" + strings.Repeat("x", 201),
	} {
		status, _, _ = perform(t, app, http.MethodGet, path, nil, ownerCookie)
		if status != http.StatusBadRequest {
			t.Fatalf("invalid page request %q status = %d", path, status)
		}
	}

	commentsPath := "/api/v1/projects/" + projectID + "/work-items/" + itemID + "/comments"
	status, _, _ = perform(t, app, http.MethodPost, commentsPath, map[string]string{"body": "  "}, ownerCookie)
	if status != http.StatusBadRequest {
		t.Fatalf("blank comment status = %d", status)
	}
	status, body, _ = perform(t, app, http.MethodPost, commentsPath, map[string]string{"body": "Verified in the browser and CLI"}, ownerCookie)
	var comment struct {
		Comment struct {
			ID string `json:"id"`
		} `json:"comment"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &comment) != nil {
		t.Fatalf("create comment status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, commentsPath, nil, ownerCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte("Verified in the browser and CLI")) {
		t.Fatalf("list comments status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodDelete, commentsPath+"/"+comment.Comment.ID, nil, ownerCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete comment status = %d", status)
	}

	status, body, _ = perform(t, app, http.MethodPut, "/api/v1/projects/"+projectID+"/owner/"+ids["new@example.com"], nil, ownerCookie)
	if status != http.StatusNoContent {
		t.Fatalf("transfer owner status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/projects/"+projectID+"/labels/"+label.Label.ID, nil, newOwnerCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete label status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/projects/"+projectID+"/milestones/"+milestone.Milestone.ID, nil, newOwnerCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete milestone status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/projects/"+projectID, nil, newOwnerCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete project status = %d", status)
	}

	status, body, _ = perform(t, app, http.MethodPost, "/api/v1/admin/teams", map[string]string{"organizationId": orgID, "name": "Platform"}, adminCookie)
	var team struct {
		Team struct {
			ID string `json:"id"`
		} `json:"team"`
	}
	if status != http.StatusCreated || json.Unmarshal(body, &team) != nil {
		t.Fatalf("create team status = %d, body = %s", status, body)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/admin/organizations/"+orgID, nil, adminCookie)
	if status != http.StatusConflict {
		t.Fatalf("non-empty org deletion status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/admin/teams/"+team.Team.ID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete team status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodDelete, "/api/v1/admin/organizations/"+orgID, nil, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("delete organization status = %d", status)
	}

	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/admin/users/"+ids["owner@example.com"]+"/reset-password", map[string]string{"password": "replacement secure password"}, adminCookie)
	if status != http.StatusNoContent {
		t.Fatalf("reset password status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodGet, "/api/v1/me", nil, ownerCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked owner session status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "owner@example.com", "password": "replacement secure password"}, "")
	if status != http.StatusOK {
		t.Fatalf("replacement password login status = %d", status)
	}
	status, _, _ = perform(t, app, http.MethodPost, "/api/v1/admin/users/"+adminIdentity.User.ID+"/reset-password", map[string]string{"password": "replacement secure password"}, adminCookie)
	if status != http.StatusConflict {
		t.Fatalf("self reset status = %d", status)
	}

	status, body, _ = perform(t, app, http.MethodGet, "/api/v1/admin/audit?q=owner_transferred&limit=2", nil, adminCookie)
	if status != http.StatusOK || !bytes.Contains(body, []byte("project.owner_transferred")) || !bytes.Contains(body, []byte(`"page"`)) {
		t.Fatalf("audit search status = %d, body = %s", status, body)
	}
	status, body, _ = perform(t, app, http.MethodGet, "/api/v1/ready", nil, "")
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"status":"ready"`)) {
		t.Fatalf("readiness status = %d, body = %s", status, body)
	}
}

func TestAuthenticationRateLimitUsesPeerAddress(t *testing.T) {
	storeApp := testAppWithOptions(t, Options{PublicURL: "http://simple.test", AuthAttemptsPerMinute: 1})
	status, _, _ := perform(t, storeApp, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "nobody@example.com", "password": "wrong password value"}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("first login status = %d", status)
	}
	status, body, _ := perform(t, storeApp, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "nobody@example.com", "password": "wrong password value"}, "")
	if status != http.StatusTooManyRequests || !bytes.Contains(body, []byte("too many authentication attempts")) {
		t.Fatalf("limited login status = %d, body = %s", status, body)
	}
}
