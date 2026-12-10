package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// showTime is how issues show writes a time, in the local time zone.
const showTime = "2006-01-02 15:04 -07:00"

// showIssue prints an issue for people to read: a header of its fields, its
// text indented under headings, and one timeline of activity and comments,
// oldest first. issues show --json keeps the exact text.
func (runner *Runner) showIssue(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues show")
	number := flags.Int64("number")
	jsonOutput := flags.Bool("json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *number < 1 || flags.NArg() != 0 {
		return errors.New("usage: s2d issues show [--project <name-or-slug-or-id>] --number <number>")
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return runner.showIssueJSON(ctx, config, project, *number)
	}
	issue, err := runner.resolveIssue(ctx, config, project, *number)
	if err != nil {
		return err
	}
	activity, err := runner.listIssueActivity(ctx, config, project.ID, issue.ID)
	if err != nil {
		return err
	}
	comments, err := runner.listIssueComments(ctx, config, project.ID, issue.ID)
	if err != nil {
		return err
	}
	assignee, err := runner.issueAssignee(ctx, config, project.ID, issue)
	if err != nil {
		return err
	}
	milestone := ""
	if issue.Milestone != nil {
		milestone = issue.Milestone.Title
	} else if milestone, err = runner.milestoneTitle(ctx, config, project.ID, issue.MilestoneID); err != nil {
		return err
	}
	// The issue names only its creator's ID; its first activity names the person.
	creator := "Unknown"
	for _, event := range activity {
		if event.Action == "created" {
			creator = person(event.Actor.DisplayName, event.Actor.Email)
		}
	}
	out := runner.Out
	fmt.Fprintf(out, "#%d %s\nStatus: %s\nPriority: %s\nAssignee: %s\n", issue.Number, issue.Title, issue.Status, issue.Priority, assignee)
	if milestone != "" {
		fmt.Fprintf(out, "Milestone: %s\n", milestone)
	}
	if len(issue.Labels) > 0 {
		names := make([]string, len(issue.Labels))
		for index, label := range issue.Labels {
			names[index] = label.Name
		}
		fmt.Fprintf(out, "Labels: %s\n", strings.Join(names, ", "))
	}
	if issue.DueAt != "" {
		fmt.Fprintf(out, "Due: %s\n", dueText(issue.DueAt))
	}
	fmt.Fprintf(out, "Creator: %s\nCreated: %s\nUpdated: %s\nLink: %s\n", creator, issue.CreatedAt.Local().Format(showTime), issue.UpdatedAt.Local().Format(showTime), issueLink(config, project.ID, issue))
	for _, section := range []struct{ heading, text string }{{"Description", issue.Description}, {"Acceptance notes", issue.AcceptanceNotes}} {
		if strings.TrimSpace(section.text) != "" {
			fmt.Fprintf(out, "\n%s:\n", section.heading)
			writeIndented(out, section.text)
		}
	}
	fmt.Fprintln(out, "\nActivity:")
	for _, entry := range issueTimeline(activity, comments) {
		fmt.Fprintf(out, "%s\t%s\t%s\n", entry.at.Local().Format(showTime), entry.who, entry.what)
		if entry.text != "" {
			writeIndented(out, entry.text)
		}
	}
	return nil
}

// issueAssignee names the assignee. Servers before 0.2.0 send only the ID, so
// the CLI looks it up among the project's members.
func (runner *Runner) issueAssignee(ctx context.Context, config Config, projectID string, issue *issueSummary) (string, error) {
	if issue.AssigneeID == "" {
		return "Unassigned", nil
	}
	if issue.Assignee != nil {
		return person(issue.Assignee.DisplayName, issue.Assignee.Email), nil
	}
	members, err := runner.listProjectMembers(ctx, config, projectID)
	if err != nil {
		return "", err
	}
	for _, member := range members {
		if member.User.ID == issue.AssigneeID {
			return person(member.User.DisplayName, member.User.Email), nil
		}
	}
	return "Unknown member", nil
}

type timelineEntry struct {
	at time.Time
	// rank orders entries from the same second: the issue's creation, then
	// other activity, then comments.
	rank            int
	who, what, text string
}

// issueTimeline merges activity, which the server lists newest first, with
// comments, which it lists oldest first, into one list, oldest first. Times
// are whole seconds, so ties are ordered by rank.
func issueTimeline(activity []issueActivitySummary, comments []issueCommentSummary) []timelineEntry {
	entries := make([]timelineEntry, 0, len(activity)+len(comments))
	for _, event := range slices.Backward(activity) {
		rank := 1
		if event.Action == "created" {
			rank = 0
		}
		entries = append(entries, timelineEntry{at: event.CreatedAt, rank: rank, who: person(event.Actor.DisplayName, event.Actor.Email), what: event.Detail})
	}
	for _, comment := range comments {
		entries = append(entries, timelineEntry{at: comment.CreatedAt, rank: 2, who: person(comment.Author.DisplayName, comment.Author.Email), what: "Commented:", text: comment.Body})
	}
	slices.SortStableFunc(entries, func(a, b timelineEntry) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.rank, b.rank))
	})
	return entries
}

// person names someone as Name <email>, or by name alone when the account,
// such as a deleted user's, has no email.
func person(name, email string) string {
	if email == "" {
		return name
	}
	return fmt.Sprintf("%s <%s>", name, email)
}

// dueText shows a due date set as a date, which is stored as noon UTC, as
// YYYY-MM-DD, and any other due time in local time.
func dueText(value string) string {
	due, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	due = due.UTC()
	if due.Hour() == 12 && due.Minute() == 0 && due.Second() == 0 && due.Nanosecond() == 0 {
		return due.Format("2006-01-02")
	}
	return due.Local().Format(showTime)
}

// writeIndented writes text with every line indented by two spaces, so the
// lines of one description or comment read as one block.
func writeIndented(out io.Writer, text string) {
	for line := range strings.SplitSeq(strings.TrimRight(text, "\r\n"), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			fmt.Fprintln(out)
			continue
		}
		fmt.Fprintf(out, "  %s\n", line)
	}
}
