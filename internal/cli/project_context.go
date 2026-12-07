package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Persist identity, not a name that may later belong to a different project.
// The server binding also protects configurations edited outside the CLI.
type projectSelection struct {
	Server string `json:"server"`
	ID     string `json:"id"`
}

type projectScope struct {
	Server       string               `json:"server"`
	Organization *organizationSummary `json:"organization"`
	Project      *projectSummary      `json:"project"`
}

func (runner *Runner) scopedProject(ctx context.Context, config Config, flags *commandFlags) (projectSummary, error) {
	if flagWasSet(flags.FlagSet, "project") {
		selector := strings.TrimSpace(*flags.String("project"))
		if selector == "" {
			return projectSummary{}, errors.New("--project must not be empty; provide a project name, slug or ID, or omit the flag to use the active project")
		}
		return runner.resolveProject(ctx, config, selector)
	}
	if config.ActiveProject == nil {
		return projectSummary{}, errors.New("--project is required when no active project is set; pass --project <name-or-slug-or-id> or run s2d projects use <name-or-slug-or-id>")
	}
	return runner.activeProject(ctx, config)
}

func (runner *Runner) activeProject(ctx context.Context, config Config) (projectSummary, error) {
	selection := config.ActiveProject
	if selection.Server != config.Server || selection.ID == "" {
		return projectSummary{}, errors.New("saved active project is invalid for this server; run s2d projects use <name-or-slug-or-id> or s2d projects clear")
	}
	projects, err := runner.listProjects(ctx, config)
	if err != nil {
		return projectSummary{}, fmt.Errorf("check active project: %w", err)
	}
	for _, project := range projects {
		if project.ID == selection.ID {
			return project, nil
		}
	}
	return projectSummary{}, fmt.Errorf("active project %q is no longer available (deleted or access removed); pass --project explicitly, run s2d projects use <name-or-slug-or-id>, or s2d projects clear", selection.ID)
}

func (runner *Runner) projectContext(ctx context.Context, args []string) error {
	command := args[0]
	flags := newCommandFlags("projects " + command)
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if command == "use" && (flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "") || command != "use" && flags.NArg() != 0 {
		return fmt.Errorf("invalid arguments; run s2d projects %s --help", command)
	}
	config, err := runner.loadConfig()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if command == "clear" {
		if config.ActiveProject != nil {
			config.ActiveProject = nil
			if err := runner.saveConfig(config); err != nil {
				return err
			}
		}
		return runner.printProjectScope(projectScope{Server: config.Server}, *flags.Bool("json"))
	}
	if command == "current" && config.ActiveProject == nil {
		return runner.printProjectScope(projectScope{Server: config.Server}, *flags.Bool("json"))
	}
	config, err = checkedConfig(config, true)
	if err != nil {
		return err
	}
	var project projectSummary
	if command == "use" {
		project, err = runner.resolveProject(ctx, config, strings.TrimSpace(flags.Arg(0)))
	} else {
		project, err = runner.activeProject(ctx, config)
	}
	if err != nil {
		return err
	}
	organizations, err := runner.listOrganizations(ctx, config)
	if err != nil {
		return err
	}
	var organization *organizationSummary
	for _, candidate := range organizations {
		if candidate.ID == project.OrganizationID {
			organization = &candidate
			break
		}
	}
	if organization == nil {
		return fmt.Errorf("organization %q is not available; run s2d organizations list", project.OrganizationID)
	}
	if command == "use" {
		config.ActiveProject = &projectSelection{Server: config.Server, ID: project.ID}
		if err := runner.saveConfig(config); err != nil {
			return err
		}
	}
	return runner.printProjectScope(projectScope{Server: config.Server, Organization: organization, Project: &project}, *flags.Bool("json"))
}

func (runner *Runner) printProjectScope(scope projectScope, jsonOutput bool) error {
	if jsonOutput {
		return runner.writeJSON(scope)
	}
	if scope.Project == nil {
		_, err := fmt.Fprintln(runner.Out, "No active project. Pass --project <name-or-slug-or-id> or run s2d projects use <name-or-slug-or-id>.")
		return err
	}
	_, err := fmt.Fprintf(runner.Out, "Server: %s\nOrganization: %s (%s)\nProject: %s (%s)\n", scope.Server, scope.Organization.Name, scope.Organization.ID, scope.Project.Name, scope.Project.ID)
	return err
}
