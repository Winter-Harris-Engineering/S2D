package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// issueFields are the fields of an issue object, in the API's order. A field a
// server doesn't return, such as version before server 0.2.0 or url before
// 0.3.0, is left out.
var issueFields = []string{"id", "projectId", "number", "title", "description", "acceptanceNotes", "status", "priority",
	"assigneeId", "assignee", "milestoneId", "milestone", "dueAt", "labels", "creatorId", "createdAt", "updatedAt", "version", "url"}

// issueFieldList reads --fields: API field names, matched without regard to
// case, separated by commas. Repeated names count once.
func issueFieldList(value string) ([]string, error) {
	var names []string
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		name := ""
		for _, field := range issueFields {
			if strings.EqualFold(field, entry) {
				name = field
			}
		}
		if name == "" {
			return nil, fmt.Errorf("--fields names unknown issue field %q; use %s", entry, strings.Join(issueFields, ", "))
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("--fields needs at least one issue field, such as number,title,status")
	}
	return names, nil
}

// selectFields keeps only the named fields of each issue, in the order named,
// with their values exactly as the server sent them.
func selectFields(items []json.RawMessage, names []string) ([]json.RawMessage, error) {
	result := make([]json.RawMessage, len(items))
	for index, item := range items {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(item, &fields); err != nil {
			return nil, err
		}
		var object bytes.Buffer
		object.WriteByte('{')
		for _, name := range names {
			value, ok := fields[name]
			if !ok {
				continue
			}
			if object.Len() > 1 {
				object.WriteByte(',')
			}
			key, _ := json.Marshal(name)
			object.Write(key)
			object.WriteByte(':')
			object.Write(value)
		}
		object.WriteByte('}')
		result[index] = object.Bytes()
	}
	return result, nil
}

func (runner *Runner) listIssuesCommand(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues list")
	query, status, priority := flags.String("query"), flags.String("status"), flags.String("priority")
	label, milestone, assignee, due := flags.String("label"), flags.String("milestone"), flags.String("assignee"), flags.String("due")
	fields, limit, jsonOutput := flags.String("fields"), flags.Int64("limit"), flags.Bool("json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: s2d issues list [--project <name-or-slug-or-id>] [filters]")
	}
	if flagWasSet(flags.FlagSet, "limit") && *limit < 1 {
		return errors.New("--limit must be a positive whole number")
	}
	var selected []string
	if flagWasSet(flags.FlagSet, "fields") {
		if !*jsonOutput {
			return errors.New("--fields applies to --json output; human output always shows each issue's number, status, priority, assignee, and title")
		}
		var err error
		if selected, err = issueFieldList(*fields); err != nil {
			return err
		}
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
	if *jsonOutput {
		items, err := collectAtMost[json.RawMessage](ctx, runner, config, base+"/work-items", "items", filters, int(*limit))
		if err != nil {
			return err
		}
		if selected != nil {
			if items, err = selectFields(items, selected); err != nil {
				return err
			}
		}
		return runner.writeJSON(items)
	}
	issues, err := collectAtMost[issueSummary](ctx, runner, config, base+"/work-items", "items", filters, int(*limit))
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
