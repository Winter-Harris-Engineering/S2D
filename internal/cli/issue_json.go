package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

func (runner *Runner) showIssueJSON(ctx context.Context, config Config, project projectSummary, number int64) error {
	base := "/api/v1/projects/" + url.PathEscape(project.ID) + "/work-items"
	var detail struct {
		Item json.RawMessage `json:"item"`
	}
	if err := runner.request(ctx, config, http.MethodGet, base+"/by-number/"+strconv.FormatInt(number, 10), nil, &detail); err != nil {
		return issueLookupError(err, project, number)
	}
	var identity struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(detail.Item, &identity); err != nil {
		return err
	}
	var activity struct {
		Activity []json.RawMessage `json:"activity"`
	}
	path := base + "/" + url.PathEscape(identity.ID)
	if err := runner.request(ctx, config, http.MethodGet, path+"/activity", nil, &activity); err != nil {
		return err
	}
	var comments struct {
		Comments []json.RawMessage `json:"comments"`
	}
	if err := runner.request(ctx, config, http.MethodGet, path+"/comments", nil, &comments); err != nil {
		return err
	}
	if activity.Activity == nil {
		activity.Activity = []json.RawMessage{}
	}
	if comments.Comments == nil {
		comments.Comments = []json.RawMessage{}
	}
	return runner.writeJSON(map[string]any{"item": detail.Item, "activity": activity.Activity, "comments": comments.Comments})
}
