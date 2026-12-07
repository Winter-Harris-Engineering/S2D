package cli

import (
	"context"
	"net/url"
)

func (runner *Runner) listIssuesFiltered(ctx context.Context, config Config, projectID, query string) ([]issueSummary, error) {
	values := url.Values{}
	if query != "" {
		values.Set("q", query)
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/work-items"
	return collectPages[issueSummary](ctx, runner, config, path, "items", values)
}
