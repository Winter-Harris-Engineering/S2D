package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// issueLink is the issue's page in the web app. Servers from 0.3.0 send it as
// url; for older servers the CLI builds it from its configured server address.
func issueLink(config Config, projectID string, issue *issueSummary) string {
	if issue.URL != "" {
		return issue.URL
	}
	return config.Server + "/projects/" + url.PathEscape(projectID) + "/issues/" + strconv.FormatInt(issue.Number, 10)
}

func (runner *Runner) milestoneTitle(ctx context.Context, config Config, projectID, milestoneID string) (string, error) {
	if milestoneID == "" {
		return "", nil
	}
	var result struct {
		Milestones []issueMilestoneSummary `json:"milestones"`
	}
	if err := runner.request(ctx, config, http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID)+"/milestones", nil, &result); err != nil {
		return "", err
	}
	for _, milestone := range result.Milestones {
		if milestone.ID == milestoneID {
			return milestone.Title, nil
		}
	}
	return "", nil
}
