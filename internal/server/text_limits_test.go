package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// multibyte returns exactly n bytes of UTF-8, mostly 2-, 3-, and 4-byte
// characters, so it holds far fewer characters than bytes. It starts with a
// letter so that a name made from it has a slug.
func multibyte(n int) string {
	text := "x" + strings.Repeat("é€😀", (n-1)/9)
	return text + strings.Repeat("y", n-len(text))
}

func TestMultibyteFillsExactBytes(t *testing.T) {
	for _, n := range []int{100, 101, 200, 201, 2000, 5001, 10000} {
		if text := multibyte(n); len(text) != n || !utf8.ValidString(text) || utf8.RuneCountInString(text) > n/2 {
			t.Fatalf("multibyte(%d) has %d bytes and %d characters", n, len(text), utf8.RuneCountInString(text))
		}
	}
}

// Every text limit counts bytes of UTF-8: multibyte text exactly at the limit
// is accepted, and one byte more is rejected with a message giving the limit
// in bytes, though it has far fewer characters than the limit.
func TestTextLimitsCountBytes(t *testing.T) {
	f := newAPIFixture(t)
	project := "/api/v1/projects/" + f.projectID
	created := func(status int, body []byte, _ string) string {
		t.Helper()
		var result struct{ Item struct{ ID string } }
		if status != http.StatusCreated || json.Unmarshal(body, &result) != nil {
			t.Fatalf("create issue = %d %s", status, body)
		}
		return result.Item.ID
	}
	itemID := created(perform(t, f.app, http.MethodPost, project+"/work-items", map[string]string{"title": "Limits", "status": "ready", "priority": "medium"}, f.adminCookie))
	issue := func(field string) func(string) (int, []byte) {
		return func(text string) (int, []byte) {
			body := map[string]string{"title": "Limits", "status": "ready", "priority": "medium", field: text}
			status, response, _ := perform(t, f.app, http.MethodPost, project+"/work-items", body, f.adminCookie)
			return status, response
		}
	}
	send := func(method, path, cookie string, body func(string) map[string]string) func(string) (int, []byte) {
		return func(text string) (int, []byte) {
			status, response, _ := perform(t, f.app, method, path, body(text), cookie)
			return status, response
		}
	}
	unique := 0
	name := func() string { unique++; return "Limit " + strings.Repeat("n", unique) }
	for _, check := range []struct {
		name   string
		limit  int
		ok     int
		submit func(string) (int, []byte)
		detail string
	}{
		{"issue title", 200, http.StatusCreated, issue("title"), "title must not exceed 200 bytes"},
		{"issue description", 10000, http.StatusCreated, issue("description"), "description must not exceed 10000 bytes"},
		{"issue acceptance notes", 10000, http.StatusCreated, issue("acceptanceNotes"), "acceptanceNotes must not exceed 10000 bytes"},
		{"issue title update", 200, http.StatusOK, send(http.MethodPatch, project+"/work-items/"+itemID, f.adminCookie, func(text string) map[string]string { return map[string]string{"title": text} }), "title must not exceed 200 bytes"},
		{"comment", 5000, http.StatusCreated, send(http.MethodPost, project+"/work-items/"+itemID+"/comments", f.adminCookie, func(text string) map[string]string { return map[string]string{"body": text} }), "body must not exceed 5000 bytes"},
		{"project description", 2000, http.StatusCreated, send(http.MethodPost, "/api/v1/projects", f.adminCookie, func(text string) map[string]string {
			return map[string]string{"organizationId": f.orgID, "name": name(), "description": text}
		}), "description must not exceed 2000 bytes"},
		{"project description update", 2000, http.StatusOK, send(http.MethodPatch, project, f.adminCookie, func(text string) map[string]string {
			return map[string]string{"name": "Limits project", "description": text}
		}), "description must not exceed 2000 bytes"},
		{"milestone description", 2000, http.StatusCreated, send(http.MethodPost, project+"/milestones", f.adminCookie, func(text string) map[string]string { return map[string]string{"title": name(), "description": text} }), "description must not exceed 2000 bytes"},
		{"milestone title", 100, http.StatusCreated, send(http.MethodPost, project+"/milestones", f.adminCookie, func(text string) map[string]string { return map[string]string{"title": text} }), "title must be between 2 and 100 bytes"},
		{"label name", 100, http.StatusCreated, send(http.MethodPost, project+"/labels", f.adminCookie, func(text string) map[string]string { return map[string]string{"name": text, "color": "#3366cc"} }), "name must be between 2 and 100 bytes"},
		{"project name", 100, http.StatusCreated, send(http.MethodPost, "/api/v1/projects", f.adminCookie, func(text string) map[string]string { return map[string]string{"organizationId": f.orgID, "name": text} }), "name must be between 2 and 100 bytes"},
		{"organization name", 100, http.StatusCreated, send(http.MethodPost, "/api/v1/admin/organizations", f.adminCookie, func(text string) map[string]string { return map[string]string{"name": text} }), "name must be between 2 and 100 bytes"},
		{"team name", 100, http.StatusCreated, send(http.MethodPost, "/api/v1/admin/teams", f.adminCookie, func(text string) map[string]string { return map[string]string{"organizationId": f.orgID, "name": text} }), "name must be between 2 and 100 bytes"},
		{"display name", 100, http.StatusOK, send(http.MethodPatch, "/api/v1/account/profile", f.adminCookie, func(text string) map[string]string {
			return map[string]string{"displayName": text, "email": "admin@example.com"}
		}), "displayName must be between 2 and 100 bytes"},
		{"CLI client name", 100, http.StatusCreated, send(http.MethodPost, "/api/v1/auth/device/start", "", func(text string) map[string]string { return map[string]string{"clientName": text} }), "clientName must not exceed 100 bytes"},
		{"search", 200, http.StatusOK, func(text string) (int, []byte) {
			status, response, _ := perform(t, f.app, http.MethodGet, "/api/v1/projects?q="+url.QueryEscape(text), nil, f.adminCookie)
			return status, response
		}, "q must not exceed 200 bytes"},
	} {
		t.Run(check.name, func(t *testing.T) {
			if status, body := check.submit(multibyte(check.limit)); status != check.ok {
				t.Fatalf("%d bytes = %d %s, want %d", check.limit, status, body, check.ok)
			}
			status, body := check.submit(multibyte(check.limit + 1))
			var problem struct{ Detail string }
			if status != http.StatusBadRequest || json.Unmarshal(body, &problem) != nil || problem.Detail != check.detail {
				t.Fatalf("%d bytes = %d %s, want 400 %q", check.limit+1, status, body, check.detail)
			}
		})
	}
}

// Lowercasing can lengthen a search, so the limit applies to the text sent.
func TestSearchLimitAppliesBeforeLowercasing(t *testing.T) {
	f := newAPIFixture(t)
	// "Ⱥ" is 2 bytes and its lowercase "ⱥ" is 3.
	query := strings.Repeat("Ⱥ", searchLimit/2)
	if len(strings.ToLower(query)) <= searchLimit {
		t.Fatal("the lowercase query should be longer than the limit")
	}
	if status, body, _ := perform(t, f.app, http.MethodGet, "/api/v1/projects?q="+url.QueryEscape(query), nil, f.adminCookie); status != http.StatusOK {
		t.Fatalf("search of %d bytes = %d %s", len(query), status, body)
	}
}

func TestBlankTitleAndCommentSayBlank(t *testing.T) {
	f := newAPIFixture(t)
	project := "/api/v1/projects/" + f.projectID
	status, body, _ := perform(t, f.app, http.MethodPost, project+"/work-items", map[string]string{"title": " \n ", "status": "ready", "priority": "medium"}, f.adminCookie)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "title must not be blank") {
		t.Fatalf("blank title = %d %s", status, body)
	}
	status, body, _ = perform(t, f.app, http.MethodPost, project+"/work-items", map[string]string{"title": "Commented", "status": "ready", "priority": "medium"}, f.adminCookie)
	var created struct{ Item struct{ ID string } }
	if status != http.StatusCreated || json.Unmarshal(body, &created) != nil {
		t.Fatalf("create = %d %s", status, body)
	}
	status, body, _ = perform(t, f.app, http.MethodPost, project+"/work-items/"+created.Item.ID+"/comments", map[string]string{"body": " \t\n"}, f.adminCookie)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "body must not be blank") {
		t.Fatalf("blank comment = %d %s", status, body)
	}
}
