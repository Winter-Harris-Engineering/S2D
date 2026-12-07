package cli

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

func (runner *Runner) deleteIssue(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues delete")
	number := flags.Int64("number")
	confirm := flags.Bool("confirm")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *number < 1 || flags.NArg() != 0 {
		return errors.New("usage: s2d issues delete [--project <name-or-slug-or-id>] --number <number> --confirm")
	}
	if !*confirm {
		return errors.New("--confirm is required to permanently delete an issue")
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	issue, err := runner.resolveIssue(ctx, config, project, *number)
	if err != nil {
		return err
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/work-items/by-number/" + strconv.FormatInt(*number, 10)
	if err := runner.request(ctx, config, http.MethodDelete, path, nil, nil); err != nil {
		return err
	}
	return runner.deleted(*flags.Bool("json"), "issue", project.ID, issue.ID, issue.Number, "Deleted #%d %s\n", issue.Number, issue.Title)
}
