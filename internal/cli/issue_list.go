package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

func (runner *Runner) listIssuesCommand(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues list")
	query, status, priority := flags.String("query"), flags.String("status"), flags.String("priority")
	label, milestone, assignee, due := flags.String("label"), flags.String("milestone"), flags.String("assignee"), flags.String("due")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: s2d issues list [--project <name-or-slug-or-id>] [filters]")
	}
	statusValue, priorityValue := "backlog", "medium"
	if *status != "" {
		statusValue = *status
	}
	if *priority != "" {
		priorityValue = *priority
	}
	if err := validateIssueFields(statusValue, priorityValue); err != nil {
		return err
	}
	if *due != "" && *due != "overdue" && *due != "upcoming" {
		return fmt.Errorf("invalid due filter %q; use overdue or upcoming", *due)
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	filters := url.Values{}
	for name, value := range map[string]string{"q": *query, "status": *status, "priority": *priority, "due": *due} {
		if value != "" {
			filters.Set(name, value)
		}
	}
	if *due != "" {
		// Like the web app, compare due dates with the local calendar day.
		filters.Set("today", time.Now().Format("2006-01-02"))
	}
	base := "/api/v1/projects/" + url.PathEscape(project.ID)
	if *label != "" {
		// Older servers ignore a label filter and would list every issue.
		if err := runner.requireServer(ctx, config, issueVersionsServer, "--label"); err != nil {
			return err
		}
		value := "none"
		if !strings.EqualFold(strings.TrimSpace(*label), "none") {
			found, err := runner.resolveLabel(ctx, config, base+"/labels", strings.TrimSpace(*label))
			if err != nil {
				return err
			}
			value = found.ID
		}
		filters.Set("label", value)
	}
	if *milestone != "" {
		value := "none"
		if !strings.EqualFold(strings.TrimSpace(*milestone), "none") {
			found, err := runner.resolveMilestone(ctx, config, base+"/milestones", strings.TrimSpace(*milestone))
			if err != nil {
				return err
			}
			value = found.ID
		}
		filters.Set("milestone", value)
	}
	if *assignee != "" {
		value, err := runner.resolveAssignee(ctx, config, project.ID, *assignee)
		if err != nil {
			return err
		}
		if value == "" {
			value = "unassigned"
		}
		filters.Set("assignee", value)
	}
	if *flags.Bool("json") {
		return runner.listJSON(ctx, config, base+"/work-items", "items", filters)
	}
	issues, err := collectPages[issueSummary](ctx, runner, config, base+"/work-items", "items", filters)
	if err != nil {
		return err
	}
	if len(issues) == 0 && len(filters) > 0 {
		fmt.Fprintf(runner.Out, "No issues in %s match these filters\n", project.Name)
		return nil
	}
	if len(issues) == 0 {
		fmt.Fprintf(runner.Out, "No issues in %s\n", project.Name)
		return nil
	}
	members, err := runner.listProjectMembers(ctx, config, project.ID)
	if err != nil {
		return err
	}
	memberByID := make(map[string]projectMemberSummary, len(members))
	for _, member := range members {
		memberByID[member.User.ID] = member
	}
	for _, issue := range issues {
		assignee := "unassigned"
		if issue.AssigneeID != "" {
			assignee = "unknown member"
			if member, ok := memberByID[issue.AssigneeID]; ok {
				assignee = fmt.Sprintf("%s <%s>", member.User.DisplayName, member.User.Email)
			}
		}
		fmt.Fprintf(runner.Out, "#%d\t%s\t%s\t%s\t%s\n", issue.Number, issue.Status, issue.Priority, assignee, issue.Title)
	}
	return nil
}
