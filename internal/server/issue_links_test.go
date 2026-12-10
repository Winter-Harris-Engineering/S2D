package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"s2d/internal/core"
)

func TestIssueAndCommentLinksUseThePublicURL(t *testing.T) {
	api := newIssueAPI(t)
	created := api.create()
	link := fmt.Sprintf("http://simple.test/projects/%s/issues/%d", api.projectID, created.Number)
	check := func(source, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s url = %q, want %q", source, got, want)
		}
	}
	check("create", created.URL, link)
	check("show", api.item(api.expect(http.MethodGet, fmt.Sprintf("/work-items/by-number/%d", created.Number), nil, http.StatusOK)).URL, link)
	var list struct{ Items []core.WorkItem }
	api.decode(api.expect(http.MethodGet, "/work-items", nil, http.StatusOK), &list)
	if len(list.Items) != 1 {
		t.Fatalf("list = %+v", list.Items)
	}
	check("list", list.Items[0].URL, link)
	check("update", api.item(api.patch(created.ID, map[string]any{"title": "Renamed"}, http.StatusOK)).URL, link)
	check("conflict", api.item(api.patch(created.ID, map[string]any{"title": "Stale", "ifVersion": 1}, http.StatusConflict)).URL, link)

	var posted struct{ Comment core.WorkItemComment }
	api.decode(api.expect(http.MethodPost, "/work-items/"+created.ID+"/comments", map[string]string{"body": "Looks good"}, http.StatusCreated), &posted)
	check("new comment", posted.Comment.URL, link+"#comment-"+posted.Comment.ID)
	var comments struct{ Comments []core.WorkItemComment }
	api.decode(api.expect(http.MethodGet, "/work-items/"+created.ID+"/comments", nil, http.StatusOK), &comments)
	if len(comments.Comments) != 1 {
		t.Fatalf("comments = %+v", comments.Comments)
	}
	check("comment list", comments.Comments[0].URL, posted.Comment.URL)

	// A request that reaches the server under another host name, as behind a
	// reverse proxy, still gets links under the public URL.
	request := httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+api.projectID+"/work-items/by-number/1", nil)
	request.Host = "10.0.0.5:8080"
	request.Header.Set("X-Forwarded-Host", "internal.example")
	request.Header.Set("Cookie", api.adminCookie)
	recorder := httptest.NewRecorder()
	api.app.ServeHTTP(recorder, request)
	var shown struct{ Item core.WorkItem }
	if err := json.Unmarshal(recorder.Body.Bytes(), &shown); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("proxied show = %d %s (%v)", recorder.Code, recorder.Body, err)
	}
	check("proxied show", shown.Item.URL, link)
}
