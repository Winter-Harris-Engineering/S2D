package cli

import (
	"context"
	"net/http"
	"net/url"
)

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
