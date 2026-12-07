package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

type issueLabelSummary struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type issueMilestoneSummary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	DueAt       string `json:"dueAt"`
	Closed      bool   `json:"closed"`
}

type issueCommentSummary struct {
	Author struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	} `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func (runner *Runner) commentIssue(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues comment")
	number := flags.Int64("number")
	body := flags.String("body")
	bodyFile := flags.String("body-file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *number < 1 || flags.NArg() != 0 {
		return errors.New("a positive --number and --body or --body-file are required; positional arguments are not accepted")
	}
	provided := map[string]bool{}
	flags.Visit(func(value *flag.Flag) { provided[value.Name] = true })
	if provided["body"] == provided["body-file"] {
		return errors.New("provide exactly one of --body or --body-file")
	}
	if provided["body-file"] {
		file, err := os.Open(*bodyFile)
		if err != nil {
			return fmt.Errorf("read comment file: %w", err)
		}
		defer file.Close()
		content, err := io.ReadAll(io.LimitReader(file, 5001))
		if err != nil {
			return fmt.Errorf("read comment file: %w", err)
		}
		if len(content) > 5000 {
			return errors.New("comment file must not exceed 5000 bytes")
		}
		if !utf8.Valid(content) {
			return errors.New("comment file must be UTF-8")
		}
		*body = string(content)
	}
	if strings.TrimSpace(*body) == "" {
		return errors.New("comment body must not be empty")
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	issue, err := runner.resolveIssue(ctx, config, project, *number)
	if err != nil {
		return err
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/work-items/" + url.PathEscape(issue.ID) + "/comments"
	if done, err := runner.mutation(ctx, config, http.MethodPost, path, map[string]string{"body": *body}, nil, *flags.Bool("json")); done || err != nil {
		return err
	}
	fmt.Fprintf(runner.Out, "Commented on #%d %s\n", issue.Number, issue.Title)
	return nil
}

func (runner *Runner) listIssueComments(ctx context.Context, config Config, projectID, issueID string) ([]issueCommentSummary, error) {
	var result struct {
		Comments []issueCommentSummary `json:"comments"`
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/work-items/" + url.PathEscape(issueID) + "/comments"
	if err := runner.request(ctx, config, http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return result.Comments, nil
}

func (runner *Runner) resolvePlanningFields(ctx context.Context, config Config, projectID, milestoneSelector, labelSelectors string) (string, []string, error) {
	milestoneID := ""
	if selector := strings.TrimSpace(milestoneSelector); selector != "" && !strings.EqualFold(selector, "none") {
		var result struct {
			Milestones []issueMilestoneSummary `json:"milestones"`
		}
		if err := runner.request(ctx, config, http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID)+"/milestones", nil, &result); err != nil {
			return "", nil, err
		}
		for _, candidate := range result.Milestones {
			if candidate.ID == selector || strings.EqualFold(candidate.Title, selector) {
				if milestoneID != "" {
					return "", nil, fmt.Errorf("milestone %q is ambiguous; use an ID", selector)
				}
				milestoneID = candidate.ID
			}
		}
		if milestoneID == "" {
			return "", nil, fmt.Errorf("milestone %q was not found", selector)
		}
	}
	selectors := splitSelectors(labelSelectors)
	if len(selectors) == 0 {
		return milestoneID, []string{}, nil
	}
	var result struct {
		Labels []issueLabelSummary `json:"labels"`
	}
	if err := runner.request(ctx, config, http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID)+"/labels", nil, &result); err != nil {
		return "", nil, err
	}
	labelIDs := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		matched := ""
		for _, candidate := range result.Labels {
			if candidate.ID == selector || strings.EqualFold(candidate.Name, selector) {
				matched = candidate.ID
				break
			}
		}
		if matched == "" {
			return "", nil, fmt.Errorf("label %q was not found", selector)
		}
		labelIDs = append(labelIDs, matched)
	}
	return milestoneID, labelIDs, nil
}

func splitSelectors(value string) []string {
	var result []string
	for _, candidate := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" && !strings.EqualFold(trimmed, "none") {
			result = append(result, trimmed)
		}
	}
	return result
}

func normalizeDueDate(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "none") {
		return "", nil
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 12, 0, 0, 0, time.UTC).Format(time.RFC3339), nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "", errors.New("due date must be YYYY-MM-DD, RFC3339, or none")
	}
	return parsed.UTC().Format(time.RFC3339), nil
}
