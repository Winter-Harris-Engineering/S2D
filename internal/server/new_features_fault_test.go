package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

var featureFailure = errors.New("feature database failure")

type featureErrorBackend struct{ authorizedErrorBackend }

func (featureErrorBackend) ListProjectLabels(context.Context, string) ([]core.ProjectLabel, error) {
	return nil, featureFailure
}
func (featureErrorBackend) CreateProjectLabel(context.Context, string, string, string) (core.ProjectLabel, error) {
	return core.ProjectLabel{}, featureFailure
}
func (featureErrorBackend) DeleteProjectLabel(context.Context, string, string) error {
	return featureFailure
}
func (featureErrorBackend) ListProjectMilestones(context.Context, string) ([]core.ProjectMilestone, error) {
	return nil, featureFailure
}
func (featureErrorBackend) CreateProjectMilestone(context.Context, string, string, string, *time.Time) (core.ProjectMilestone, error) {
	return core.ProjectMilestone{}, featureFailure
}
func (featureErrorBackend) UpdateProjectMilestone(context.Context, string, string, string, string, *time.Time, bool) (core.ProjectMilestone, error) {
	return core.ProjectMilestone{}, featureFailure
}
func (featureErrorBackend) DeleteProjectMilestone(context.Context, string, string) error {
	return featureFailure
}
func (featureErrorBackend) ListWorkItemComments(context.Context, string, string) ([]core.WorkItemComment, error) {
	return nil, featureFailure
}
func (featureErrorBackend) CreateWorkItemComment(context.Context, string, string, string, string) (core.WorkItemComment, error) {
	return core.WorkItemComment{}, featureFailure
}
func (featureErrorBackend) DeleteWorkItemComment(context.Context, string, string, string, string, bool) error {
	return featureFailure
}
func (featureErrorBackend) Ready(context.Context) error { return featureFailure }
func (featureErrorBackend) UserByID(context.Context, string) (core.User, error) {
	return core.User{}, featureFailure
}
func (featureErrorBackend) ListTeams(context.Context, string, bool) ([]core.Team, error) {
	return nil, featureFailure
}
func (featureErrorBackend) DeleteTeam(context.Context, string) error { return featureFailure }
func (featureErrorBackend) DeleteProject(context.Context, string) error {
	return featureFailure
}
func (featureErrorBackend) TransferProjectOwner(context.Context, string, string) error {
	return featureFailure
}
func (featureErrorBackend) ListAudit(context.Context) ([]core.AuditEvent, error) {
	return nil, featureFailure
}
func (featureErrorBackend) RecordAudit(context.Context, string, string, string, string, string, string) error {
	return featureFailure
}

type missingProjectBackend struct{ featureErrorBackend }

func (missingProjectBackend) ProjectForUser(context.Context, string, string, bool) (core.Project, error) {
	return core.Project{}, core.ErrNotFound
}

type resetFailureBackend struct{ featureErrorBackend }

func (resetFailureBackend) UserByID(context.Context, string) (core.User, error) {
	return core.User{ID: "target", DisplayName: "Target"}, nil
}
func (resetFailureBackend) ResetUserPassword(context.Context, string, string) error {
	return featureFailure
}

type deleteTeamFailureBackend struct{ featureErrorBackend }

func (deleteTeamFailureBackend) ListTeams(context.Context, string, bool) ([]core.Team, error) {
	return []core.Team{{ID: "t", Name: "Team"}}, nil
}

type transferFailureBackend struct{ featureErrorBackend }

func (transferFailureBackend) UserByID(context.Context, string) (core.User, error) {
	return core.User{ID: "target", DisplayName: "Target"}, nil
}

func callDirect(handler http.HandlerFunc, method, body string, params map[string]string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler(recorder, directRequest(method, body, core.User{ID: "admin", Role: core.RoleAdmin}, params))
	return recorder
}

func TestCollaborationHandlerFailures(t *testing.T) {
	params := map[string]string{"projectID": "p", "workItemID": "i", "labelID": "l", "milestoneID": "m", "commentID": "c"}
	errorServer := &Server{store: featureErrorBackend{}, logger: discardLogger()}
	checks := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
	}{
		{"list labels", errorServer.listProjectLabels, http.MethodGet, ""},
		{"create label", errorServer.createProjectLabel, http.MethodPost, `{"name":"Feature","color":"#3366cc"}`},
		{"delete label", errorServer.deleteProjectLabel, http.MethodDelete, ""},
		{"list milestones", errorServer.listProjectMilestones, http.MethodGet, ""},
		{"create milestone", errorServer.createProjectMilestone, http.MethodPost, `{"title":"Version One"}`},
		{"update milestone", errorServer.updateProjectMilestone, http.MethodPatch, `{"title":"Version One"}`},
		{"delete milestone", errorServer.deleteProjectMilestone, http.MethodDelete, ""},
		{"list comments", errorServer.listWorkItemComments, http.MethodGet, ""},
		{"create comment", errorServer.createWorkItemComment, http.MethodPost, `{"body":"Comment"}`},
		{"delete comment", errorServer.deleteWorkItemComment, http.MethodDelete, ""},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if recorder := callDirect(check.handler, check.method, check.body, params); recorder.Code < 400 {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}

	invalid := []struct {
		name    string
		handler http.HandlerFunc
		body    string
	}{
		{"label JSON", errorServer.createProjectLabel, "{"},
		{"label name", errorServer.createProjectLabel, `{"name":"x","color":"#3366cc"}`},
		{"label color", errorServer.createProjectLabel, `{"name":"Feature","color":"blue"}`},
		{"milestone JSON", errorServer.createProjectMilestone, "{"},
		{"milestone name", errorServer.createProjectMilestone, `{"title":"x"}`},
		{"milestone description", errorServer.createProjectMilestone, `{"title":"Version","description":"` + strings.Repeat("d", 2001) + `"}`},
		{"milestone date", errorServer.updateProjectMilestone, `{"title":"Version","dueAt":"tomorrow"}`},
		{"comment JSON", errorServer.createWorkItemComment, "{"},
		{"comment blank", errorServer.createWorkItemComment, `{"body":" "}`},
	}
	for _, check := range invalid {
		t.Run(check.name, func(t *testing.T) {
			if recorder := callDirect(check.handler, http.MethodPost, check.body, params); recorder.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}

	denied := &Server{store: missingProjectBackend{}, logger: discardLogger()}
	for _, handler := range []http.HandlerFunc{
		denied.listProjectLabels, denied.createProjectLabel, denied.deleteProjectLabel,
		denied.listProjectMilestones, denied.createProjectMilestone, denied.updateProjectMilestone, denied.deleteProjectMilestone,
		denied.listWorkItemComments, denied.createWorkItemComment, denied.deleteWorkItemComment,
	} {
		if recorder := callDirect(handler, http.MethodPost, `{}`, params); recorder.Code != http.StatusNotFound {
			t.Fatalf("denied status=%d body=%s", recorder.Code, recorder.Body.String())
		}
	}
	if _, err := parseOptionalDate("not-a-date"); err == nil {
		t.Fatal("invalid optional date accepted")
	}
}

func TestOperationsHandlerFailures(t *testing.T) {
	params := map[string]string{"organizationID": "o", "teamID": "t", "projectID": "p", "userID": "target"}
	errorServer := &Server{store: featureErrorBackend{}, logger: discardLogger()}
	if recorder := callDirect(errorServer.readiness, http.MethodGet, "", nil); recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("readiness=%d", recorder.Code)
	}
	for _, body := range []string{"{", `{"password":"short"}`} {
		if recorder := callDirect(errorServer.resetUserPassword, http.MethodPost, body, params); recorder.Code != http.StatusBadRequest {
			t.Fatalf("reset validation=%d body=%s", recorder.Code, recorder.Body.String())
		}
	}
	if recorder := callDirect(errorServer.resetUserPassword, http.MethodPost, `{"password":"replacement secure password"}`, params); recorder.Code < 400 {
		t.Fatalf("reset lookup=%d body=%s", recorder.Code, recorder.Body.String())
	}
	originalHash := hashPassword
	hashPassword = func(string) (string, error) { return "", featureFailure }
	if recorder := callDirect(errorServer.resetUserPassword, http.MethodPost, `{"password":"replacement secure password"}`, params); recorder.Code != http.StatusBadRequest {
		t.Fatalf("reset hash=%d body=%s", recorder.Code, recorder.Body.String())
	}
	hashPassword = originalHash
	t.Cleanup(func() { hashPassword = originalHash })

	resetServer := &Server{store: resetFailureBackend{}, logger: discardLogger()}
	if recorder := callDirect(resetServer.resetUserPassword, http.MethodPost, `{"password":"replacement secure password"}`, params); recorder.Code < 400 {
		t.Fatalf("reset store=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder := callDirect(errorServer.deleteTeam, http.MethodDelete, "", params); recorder.Code < 400 {
		t.Fatalf("team list=%d body=%s", recorder.Code, recorder.Body.String())
	}
	teamServer := &Server{store: deleteTeamFailureBackend{}, logger: discardLogger()}
	if recorder := callDirect(teamServer.deleteTeam, http.MethodDelete, "", params); recorder.Code < 400 {
		t.Fatalf("team delete=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder := callDirect(errorServer.deleteProject, http.MethodDelete, "", params); recorder.Code < 400 {
		t.Fatalf("project delete=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder := callDirect(errorServer.transferProjectOwner, http.MethodPut, "", params); recorder.Code < 400 {
		t.Fatalf("transfer lookup=%d body=%s", recorder.Code, recorder.Body.String())
	}
	transferServer := &Server{store: transferFailureBackend{}, logger: discardLogger()}
	if recorder := callDirect(transferServer.transferProjectOwner, http.MethodPut, "", params); recorder.Code < 400 {
		t.Fatalf("transfer store=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder := callDirect(errorServer.listAudit, http.MethodGet, "", nil); recorder.Code != http.StatusInternalServerError {
		t.Fatalf("audit=%d body=%s", recorder.Code, recorder.Body.String())
	}
	request := directRequest(http.MethodPost, "", core.User{ID: "admin", Role: core.RoleAdmin}, nil)
	errorServer.recordAuditForActor(request, "admin", "action", "target", "id", "name", "detail")

	denied := &Server{store: missingProjectBackend{}, logger: discardLogger()}
	for _, handler := range []http.HandlerFunc{denied.deleteProject, denied.transferProjectOwner} {
		if recorder := callDirect(handler, http.MethodDelete, "", params); recorder.Code != http.StatusNotFound {
			t.Fatalf("denied operation=%d", recorder.Code)
		}
	}
}

func TestPaginationAndRateLimiterTails(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?cursor="+encodeCursor(2), nil)
	if writePage(recorder, request, "values", []string{"one"}, func(value string) string { return value }) {
		t.Fatal("out-of-range cursor accepted")
	}
	if offset, err := decodeCursor(encodeCursor(1)); err != nil || offset != 1 {
		t.Fatalf("offset=%d err=%v", offset, err)
	}
	if _, err := decodeCursor("MDE"); err == nil {
		t.Fatal("noncanonical cursor accepted")
	}
	limiter := newAuthRateLimiter(3, nil, discardLogger())
	now := time.Unix(1000, 0)
	limiter.now = func() time.Time { return now }
	if !limiter.allow("peer") || !limiter.allow("peer") {
		t.Fatal("incrementing limiter rejected an allowed request")
	}
	now = now.Add(time.Minute)
	if !limiter.allow("peer") {
		t.Fatal("rolled limiter window was not reset")
	}
}
