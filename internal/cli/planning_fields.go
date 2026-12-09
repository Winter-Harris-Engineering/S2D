package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func (runner *Runner) labels(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: s2d labels <list|create|delete> [--project <name-or-slug-or-id>]")
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	flags := newCommandFlags("labels " + args[0])
	var name, color, labelSelector *string
	jsonOutput := flags.Bool("json")
	switch args[0] {
	case "list":
		// JSON is available for reads and writes.
	case "create":
		name = flags.String("name")
		color = flags.String("color")
	case "delete":
		labelSelector = flags.String("label")
	default:
		return fmt.Errorf("unknown labels command %q", args[0])
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("positional arguments are not accepted; run s2d help")
	}
	if name != nil && (strings.TrimSpace(*name) == "" || *color == "") {
		return errors.New("--name and --color are required")
	}
	if labelSelector != nil && strings.TrimSpace(*labelSelector) == "" {
		return errors.New("--label is required")
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/labels"
	switch args[0] {
	case "list":
		if *jsonOutput {
			return runner.listJSON(ctx, config, path, "labels", nil)
		}
		labels, err := runner.listLabels(ctx, config, path)
		if err != nil {
			return err
		}
		if len(labels) == 0 {
			fmt.Fprintf(runner.Out, "No labels in %s\n", project.Name)
		}
		for _, label := range labels {
			fmt.Fprintf(runner.Out, "%s\t%s\t%s\n", label.Name, label.Color, label.ID)
		}
	case "create":
		var result struct {
			Label issueLabelSummary `json:"label"`
		}
		if done, err := runner.mutation(ctx, config, http.MethodPost, path, map[string]string{"name": *name, "color": *color}, &result, *jsonOutput); done || err != nil {
			return err
		}
		fmt.Fprintf(runner.Out, "Created label %s (%s)\n", result.Label.Name, result.Label.ID)
	case "delete":
		label, err := runner.resolveLabel(ctx, config, path, *labelSelector)
		if err != nil {
			return err
		}
		if err := runner.request(ctx, config, http.MethodDelete, path+"/"+url.PathEscape(label.ID), nil, nil); err != nil {
			return err
		}
		return runner.deleted(*jsonOutput, "label", project.ID, label.ID, 0, "Deleted label %s\n", label.Name)
	}
	return nil
}

func (runner *Runner) listLabels(ctx context.Context, config Config, path string) ([]issueLabelSummary, error) {
	var result struct {
		Labels []issueLabelSummary `json:"labels"`
	}
	if err := runner.request(ctx, config, http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return result.Labels, nil
}

func (runner *Runner) resolveLabel(ctx context.Context, config Config, path, selector string) (issueLabelSummary, error) {
	labels, err := runner.listLabels(ctx, config, path)
	if err != nil {
		return issueLabelSummary{}, err
	}
	var match issueLabelSummary
	for _, label := range labels {
		if label.ID == selector || strings.EqualFold(label.Name, selector) {
			if match.ID != "" {
				return issueLabelSummary{}, fmt.Errorf("label %q is ambiguous; use an ID", selector)
			}
			match = label
		}
	}
	if match.ID == "" {
		return issueLabelSummary{}, fmt.Errorf("label %q was not found", selector)
	}
	return match, nil
}

func (runner *Runner) milestones(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: s2d milestones <list|create|update|delete> [--project <name-or-slug-or-id>]")
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	flags := newCommandFlags("milestones " + args[0])
	var title, description, due, milestoneSelector *string
	var closed *bool
	jsonOutput := flags.Bool("json")
	switch args[0] {
	case "list":
		// JSON is available for reads and writes.
	case "create":
		title = flags.String("title")
		description = flags.String("description")
		due = flags.String("due")
	case "update":
		milestoneSelector = flags.String("milestone")
		title = flags.String("title")
		description = flags.String("description")
		due = flags.String("due")
		closed = flags.Bool("closed")
	case "delete":
		milestoneSelector = flags.String("milestone")
	default:
		return fmt.Errorf("unknown milestones command %q", args[0])
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("positional arguments are not accepted; run s2d help")
	}
	if args[0] == "create" && strings.TrimSpace(*title) == "" {
		return errors.New("--title is required")
	}
	if args[0] == "create" || args[0] == "update" {
		if err := runner.readTextFiles(flags, textSource{"description", "description-file", descriptionLimit, args[0] == "update"}); err != nil {
			return err
		}
	}
	if milestoneSelector != nil && strings.TrimSpace(*milestoneSelector) == "" {
		return errors.New("--milestone is required")
	}
	changed := map[string]bool{}
	flags.Visit(func(value *flag.Flag) { changed[value.Name] = true })
	if args[0] == "update" && !changed["title"] && !changed["description"] && !changed["due"] && !changed["closed"] {
		return errors.New("at least one milestone field must be provided")
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/milestones"
	switch args[0] {
	case "list":
		if *jsonOutput {
			return runner.listJSON(ctx, config, path, "milestones", nil)
		}
		milestones, err := runner.listMilestones(ctx, config, path)
		if err != nil {
			return err
		}
		if len(milestones) == 0 {
			fmt.Fprintf(runner.Out, "No milestones in %s\n", project.Name)
		}
		for _, milestone := range milestones {
			fmt.Fprintf(runner.Out, "%s\t%s\t%s\t%s\n", milestone.Title, milestoneState(milestone.Closed), milestoneDate(milestone.DueAt), milestone.ID)
		}
	case "create":
		dueAt, err := normalizeDueDate(*due)
		if err != nil {
			return err
		}
		var result struct {
			Milestone issueMilestoneSummary `json:"milestone"`
		}
		if done, err := runner.mutation(ctx, config, http.MethodPost, path, map[string]any{"title": *title, "description": *description, "dueAt": dueAt}, &result, *jsonOutput); done || err != nil {
			return err
		}
		fmt.Fprintf(runner.Out, "Created milestone %s (%s)\n", result.Milestone.Title, result.Milestone.ID)
	case "update":
		milestone, err := runner.resolveMilestone(ctx, config, path, *milestoneSelector)
		if err != nil {
			return err
		}
		if changed["title"] {
			milestone.Title = *title
		}
		if changed["description"] {
			milestone.Description = *description
		}
		if changed["due"] {
			milestone.DueAt, err = normalizeDueDate(*due)
			if err != nil {
				return err
			}
		}
		if changed["closed"] {
			milestone.Closed = *closed
		}
		var result struct {
			Milestone issueMilestoneSummary `json:"milestone"`
		}
		input := map[string]any{"title": milestone.Title, "description": milestone.Description, "dueAt": milestone.DueAt, "closed": milestone.Closed}
		if done, err := runner.mutation(ctx, config, http.MethodPatch, path+"/"+url.PathEscape(milestone.ID), input, &result, *jsonOutput); done || err != nil {
			return err
		}
		fmt.Fprintf(runner.Out, "Updated milestone %s (%s)\n", result.Milestone.Title, milestoneState(result.Milestone.Closed))
	case "delete":
		milestone, err := runner.resolveMilestone(ctx, config, path, *milestoneSelector)
		if err != nil {
			return err
		}
		if err := runner.request(ctx, config, http.MethodDelete, path+"/"+url.PathEscape(milestone.ID), nil, nil); err != nil {
			return err
		}
		return runner.deleted(*jsonOutput, "milestone", project.ID, milestone.ID, 0, "Deleted milestone %s\n", milestone.Title)
	}
	return nil
}

func (runner *Runner) listMilestones(ctx context.Context, config Config, path string) ([]issueMilestoneSummary, error) {
	var result struct {
		Milestones []issueMilestoneSummary `json:"milestones"`
	}
	if err := runner.request(ctx, config, http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return result.Milestones, nil
}

func (runner *Runner) resolveMilestone(ctx context.Context, config Config, path, selector string) (issueMilestoneSummary, error) {
	milestones, err := runner.listMilestones(ctx, config, path)
	if err != nil {
		return issueMilestoneSummary{}, err
	}
	var match issueMilestoneSummary
	for _, milestone := range milestones {
		if milestone.ID == selector || strings.EqualFold(milestone.Title, selector) {
			if match.ID != "" {
				return issueMilestoneSummary{}, fmt.Errorf("milestone %q is ambiguous; use an ID", selector)
			}
			match = milestone
		}
	}
	if match.ID == "" {
		return issueMilestoneSummary{}, fmt.Errorf("milestone %q was not found", selector)
	}
	return match, nil
}

func milestoneState(closed bool) string {
	if closed {
		return "closed"
	}
	return "open"
}

func milestoneDate(value string) string {
	if value == "" {
		return "-"
	}
	if len(value) >= 10 {
		return value[:10]
	}
	return value
}
