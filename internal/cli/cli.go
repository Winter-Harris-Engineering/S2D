package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"s2d/internal/core"
)

type Config struct {
	Server        string            `json:"server"`
	Token         string            `json:"token,omitempty"`
	ActiveProject *projectSelection `json:"activeProject,omitempty"`
}

type Runner struct {
	// In is standard input, which file flags read for -.
	In               io.Reader
	Out              io.Writer
	Err              io.Writer
	HTTPClient       *http.Client
	ConfigPath       string
	UpdateExecutable string
	OpenURL          func(string) error
	Sleep            func(context.Context, time.Duration) error
}

var browserCommand = exec.Command

func New() *Runner {
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Runner{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, HTTPClient: client, OpenURL: openBrowser, Sleep: sleepContext}
}

func (runner *Runner) Run(ctx context.Context, args []string) (err error) {
	key, depth := commandPath(args)
	if logger := runner.debugLogger(); logger != nil {
		command := "help"
		if key != "" && key != "help" && key != "--help" && key != "-h" {
			command = "unknown"
			if _, ok := commandCatalog[key]; ok {
				command = key
			}
		}
		started := time.Now()
		defer func() {
			logger.Debug("command finished", "command", command, "ok", err == nil,
				"duration_ms", time.Since(started).Milliseconds())
		}()
	}
	if len(args) == 0 {
		return runner.usage()
	}
	if args[0] == "help" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			return runner.usage()
		}
		return runner.showHelp(args[1:])
	}
	if args[0] == "--help" || args[0] == "-h" {
		return runner.usage()
	}
	help, jsonOutput := commandModes(key, args[depth:])
	if help {
		return runner.showHelp(strings.Fields(key))
	}
	defer func() {
		if err != nil && jsonOutput {
			var structured *APIError
			if !errors.As(err, &structured) {
				status := 0
				var remote *responseError
				if errors.As(err, &remote) {
					status = remote.status
				}
				err = &APIError{Status: status, Detail: err.Error()}
			}
		}
	}()
	switch args[0] {
	case "version", "--version", "-V":
		flags := newCommandFlags("version")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("usage: s2d version [--json]")
		}
		if *flags.Bool("json") {
			return runner.writeJSON(map[string]string{"version": Version})
		}
		_, err := fmt.Fprintf(runner.Out, "s2d v%s\n", Version)
		return err
	case "api":
		return runner.apiCommand(ctx, args[1:])
	case "update":
		return runner.updateCommand(ctx, args[1:])
	case "server":
		return runner.setServer(ctx, args[1:])
	case "login":
		return runner.login(ctx, args[1:])
	case "whoami":
		return runner.whoami(ctx, args[1:])
	case "organizations":
		return runner.organizations(ctx, args[1:])
	case "projects":
		return runner.projects(ctx, args[1:])
	case "issues":
		return runner.issues(ctx, args[1:])
	case "labels":
		return runner.labels(ctx, args[1:])
	case "milestones":
		return runner.milestones(ctx, args[1:])
	default:
		return fmt.Errorf("unknown command %q; run s2d help", args[0])
	}
}

func (runner *Runner) setServer(ctx context.Context, args []string) error {
	flags := newCommandFlags("server")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: s2d server <domain-or-IP> [--json]")
	}
	server, err := runner.discoverServer(ctx, flags.Arg(0))
	if err != nil {
		return err
	}
	config, err := runner.loadConfig()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	config.Server = server
	config.Token = ""
	config.ActiveProject = nil
	err = runner.saveConfig(config)
	if err == nil {
		if *flags.Bool("json") {
			return runner.writeJSON(map[string]any{"server": server, "authenticated": false})
		}
		_, err = fmt.Fprintf(runner.Out, "Connected to s2d at %s\n", server)
	}
	return err
}

func (runner *Runner) discoverServer(ctx context.Context, value string) (string, error) {
	candidates, err := serverCandidates(value)
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates {
		probeContext, cancel := context.WithTimeout(ctx, 3*time.Second)
		request, _ := http.NewRequestWithContext(probeContext, http.MethodGet, candidate+"/api/v1/health", nil)
		request.Header.Set("Accept", "application/json")
		response, err := runner.doHTTP(runner.HTTPClient, request, "server")
		if err != nil {
			cancel()
			continue
		}
		var health struct {
			Status     string `json:"status"`
			Service    string `json:"service"`
			APIVersion string `json:"apiVersion"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&health)
		response.Body.Close()
		cancel()
		if response.StatusCode == http.StatusOK && decodeErr == nil && health.Status == "ok" && health.Service == "s2d" && health.APIVersion == "v1" {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("could not discover an s2d server at %q (tried %s)", strings.TrimSpace(value), strings.Join(candidates, ", "))
}

func serverCandidates(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("server must be a domain name or IP address")
	}
	if strings.Contains(value, "://") {
		server, err := normalizeServerURL(value)
		if err != nil {
			return nil, err
		}
		return []string{server}, nil
	}
	parsed, err := url.Parse("//" + value)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("server must be a domain name or IP address without a path")
	}
	hostname := parsed.Hostname()
	if hostname == "" {
		return nil, errors.New("server must be a domain name or IP address")
	}
	authority := parsed.Host
	local := strings.EqualFold(hostname, "localhost") || strings.HasSuffix(strings.ToLower(hostname), ".localhost")
	if address := net.ParseIP(hostname); address != nil {
		local = address.IsLoopback() || address.IsPrivate()
	}
	if parsed.Port() != "" {
		if local {
			return []string{"http://" + authority, "https://" + authority}, nil
		}
		return []string{"https://" + authority, "http://" + authority}, nil
	}
	defaultAuthority := authority + ":8080"
	if strings.Contains(hostname, ":") {
		defaultAuthority = net.JoinHostPort(hostname, "8080")
		authority = "[" + hostname + "]"
	}
	if local {
		return []string{"http://" + defaultAuthority, "https://" + authority, "http://" + authority}, nil
	}
	return []string{"https://" + authority, "http://" + defaultAuthority, "http://" + authority}, nil
}

func (runner *Runner) login(ctx context.Context, args []string) error {
	flags := newCommandFlags("login")
	noBrowser := flags.Bool("no-browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: s2d login [--no-browser]")
	}
	config, err := runner.requireConfig(false)
	if err != nil {
		return err
	}
	var started struct {
		DeviceCode              string `json:"deviceCode"`
		UserCode                string `json:"userCode"`
		VerificationURI         string `json:"verificationUri"`
		VerificationURIComplete string `json:"verificationUriComplete"`
		ExpiresIn               int    `json:"expiresIn"`
		Interval                int    `json:"interval"`
	}
	if err := runner.request(ctx, config, http.MethodPost, "/api/v1/auth/device/start", map[string]string{"clientName": "s2d CLI"}, &started); err != nil {
		return err
	}
	jsonOutput := *flags.Bool("json")
	if jsonOutput {
		if err := json.NewEncoder(runner.Err).Encode(map[string]any{"event": "authorization_required", "verificationUri": started.VerificationURI, "userCode": started.UserCode, "expiresIn": started.ExpiresIn}); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(runner.Out, "Open %s and enter code %s\n", started.VerificationURI, started.UserCode)
	}
	if !*noBrowser {
		if err := runner.OpenURL(started.VerificationURIComplete); err != nil {
			if jsonOutput {
				if err := json.NewEncoder(runner.Err).Encode(map[string]string{"event": "browser_open_failed", "message": err.Error()}); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(runner.Err, "Could not open a browser automatically: %v\n", err)
			}
		}
	}
	interval := time.Duration(started.Interval) * time.Second
	if interval < time.Second {
		interval = 2 * time.Second
	}
	deadline := time.Now().Add(time.Duration(started.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		if err := runner.Sleep(ctx, interval); err != nil {
			return err
		}
		var token struct {
			AccessToken string `json:"accessToken"`
		}
		status, err := runner.requestStatus(ctx, config, http.MethodPost, "/api/v1/auth/device/token", map[string]string{"deviceCode": started.DeviceCode}, &token)
		if err != nil {
			return err
		}
		if status == http.StatusPreconditionRequired {
			continue
		}
		if status != http.StatusOK {
			return fmt.Errorf("login failed with status %d", status)
		}
		config.Token = token.AccessToken
		if err := runner.saveConfig(config); err != nil {
			return err
		}
		if jsonOutput {
			return runner.writeJSON(map[string]any{"server": config.Server, "authenticated": true})
		}
		fmt.Fprintln(runner.Out, "Login successful")
		return nil
	}
	return errors.New("login expired before authorization completed")
}

func (runner *Runner) whoami(ctx context.Context, args []string) error {
	flags := newCommandFlags("whoami")
	if err := flags.Parse(args); err != nil {
		return err
	}
	jsonOutput := *flags.Bool("json")
	if flags.NArg() != 0 {
		return errors.New("usage: s2d whoami [--json]")
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	var result struct {
		User core.User `json:"user"`
	}
	if err := runner.request(ctx, config, http.MethodGet, "/api/v1/me", nil, &result); err != nil {
		return err
	}
	if jsonOutput {
		return runner.writeJSON(result.User)
	}
	fmt.Fprintf(runner.Out, "%s <%s> (%s)\n", result.User.DisplayName, result.User.Email, result.User.Role)
	return nil
}

type organizationSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type projectSummary struct {
	OrganizationID string `json:"organizationId"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	CurrentRole    string `json:"currentRole"`
}

type issueSummary struct {
	ID              string              `json:"id"`
	Number          int64               `json:"number"`
	Title           string              `json:"title"`
	Description     string              `json:"description"`
	AcceptanceNotes string              `json:"acceptanceNotes"`
	Status          string              `json:"status"`
	Priority        string              `json:"priority"`
	AssigneeID      string              `json:"assigneeId"`
	MilestoneID     string              `json:"milestoneId"`
	DueAt           string              `json:"dueAt"`
	Labels          []issueLabelSummary `json:"labels"`
	Version         int64               `json:"version"`
}

type issueActivitySummary struct {
	Actor struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	} `json:"actor"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"createdAt"`
}

type projectMemberSummary struct {
	User struct {
		ID          string `json:"id"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	} `json:"user"`
}

func (runner *Runner) organizations(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != "list" {
		return errors.New("usage: s2d organizations list [--json]")
	}
	flags := newCommandFlags("organizations list")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	jsonOutput := *flags.Bool("json")
	if flags.NArg() != 0 {
		return errors.New("usage: s2d organizations list [--json]")
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	if jsonOutput {
		return runner.listJSON(ctx, config, "/api/v1/organizations", "organizations", nil)
	}
	organizations, err := runner.listOrganizations(ctx, config)
	if err != nil {
		return err
	}
	if len(organizations) == 0 {
		fmt.Fprintln(runner.Out, "No organizations available")
		return nil
	}
	for _, organization := range organizations {
		fmt.Fprintf(runner.Out, "%s\t%s\n", organization.Slug, organization.Name)
	}
	return nil
}

func (runner *Runner) listOrganizations(ctx context.Context, config Config) ([]organizationSummary, error) {
	return collectPages[organizationSummary](ctx, runner, config, "/api/v1/organizations", "organizations", nil)
}

func (runner *Runner) projects(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: s2d projects <list|create|use|current|clear>")
	}
	if args[0] == "use" || args[0] == "current" || args[0] == "clear" {
		return runner.projectContext(ctx, args)
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		flags := newCommandFlags("projects list")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		jsonOutput := *flags.Bool("json")
		if flags.NArg() != 0 {
			return errors.New("usage: s2d projects list [--json]")
		}
		if jsonOutput {
			return runner.listJSON(ctx, config, "/api/v1/projects", "projects", nil)
		}
		projects, err := runner.listProjects(ctx, config)
		if err != nil {
			return err
		}
		if len(projects) == 0 {
			fmt.Fprintln(runner.Out, "No projects yet")
			return nil
		}
		for _, project := range projects {
			fmt.Fprintf(runner.Out, "%s\t%s\t%s\n", project.Slug, project.CurrentRole, project.Name)
		}
		return nil
	case "create":
		flags := newCommandFlags("projects create")
		name := flags.String("name")
		description := flags.String("description")
		organization := flags.String("organization")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *name == "" || *organization == "" || flags.NArg() != 0 {
			return errors.New("--name and --organization are required")
		}
		if err := runner.readTextFiles(flags, textSource{"description", "description-file", descriptionLimit, false}); err != nil {
			return err
		}
		organizations, err := runner.listOrganizations(ctx, config)
		if err != nil {
			return err
		}
		organizationID := ""
		for _, candidate := range organizations {
			if candidate.Slug == *organization || candidate.ID == *organization {
				organizationID = candidate.ID
				break
			}
		}
		if organizationID == "" {
			return fmt.Errorf("organization %q is not available; run s2d organizations list", *organization)
		}
		var result struct {
			Project struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"project"`
		}
		input := map[string]string{"organizationId": organizationID, "name": *name, "description": *description}
		if done, err := runner.mutation(ctx, config, http.MethodPost, "/api/v1/projects", input, &result, *flags.Bool("json")); done || err != nil {
			return err
		}
		fmt.Fprintf(runner.Out, "Created %s (%s)\n", result.Project.Name, result.Project.ID)
		return nil
	default:
		return fmt.Errorf("unknown projects command %q", args[0])
	}
}

func (runner *Runner) listProjects(ctx context.Context, config Config) ([]projectSummary, error) {
	return collectPages[projectSummary](ctx, runner, config, "/api/v1/projects", "projects", nil)
}

func (runner *Runner) resolveProject(ctx context.Context, config Config, selector string) (projectSummary, error) {
	projects, err := runner.listProjects(ctx, config)
	if err != nil {
		return projectSummary{}, err
	}
	// IDs take precedence over another project's name or slug.
	for _, project := range projects {
		if project.ID == selector {
			return project, nil
		}
	}
	var matches []projectSummary
	for _, project := range projects {
		if project.Slug == selector || strings.EqualFold(project.Name, selector) {
			matches = append(matches, project)
		}
	}
	if len(matches) == 0 {
		return projectSummary{}, fmt.Errorf("project %q is not available; run s2d projects list", selector)
	}
	if len(matches) > 1 {
		return projectSummary{}, fmt.Errorf("project %q is ambiguous; use a project ID", selector)
	}
	return matches[0], nil
}

func (runner *Runner) issues(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: s2d issues <list|show|create|update|comment|delete>")
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		return runner.listIssuesCommand(ctx, config, args[1:])
	case "create":
		return runner.createIssue(ctx, config, args[1:])
	case "show":
		return runner.showIssue(ctx, config, args[1:])
	case "comment":
		return runner.commentIssue(ctx, config, args[1:])
	case "update":
		return runner.updateIssue(ctx, config, args[1:])
	case "delete":
		return runner.deleteIssue(ctx, config, args[1:])
	default:
		return fmt.Errorf("unknown issues command %q", args[0])
	}
}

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
	milestone, err := runner.milestoneTitle(ctx, config, project.ID, issue.MilestoneID)
	if err != nil {
		return err
	}
	fmt.Fprintf(runner.Out, "#%d %s\nStatus: %s\nPriority: %s\n", issue.Number, issue.Title, issue.Status, issue.Priority)
	if issue.Description != "" {
		fmt.Fprintf(runner.Out, "Description: %s\n", issue.Description)
	}
	if issue.AcceptanceNotes != "" {
		fmt.Fprintf(runner.Out, "Acceptance notes: %s\n", issue.AcceptanceNotes)
	}
	if issue.DueAt != "" {
		fmt.Fprintf(runner.Out, "Due: %s\n", issue.DueAt)
	}
	if milestone != "" {
		fmt.Fprintf(runner.Out, "Milestone: %s\n", milestone)
	}
	if len(issue.Labels) > 0 {
		names := make([]string, len(issue.Labels))
		for index, label := range issue.Labels {
			names[index] = label.Name
		}
		fmt.Fprintf(runner.Out, "Labels: %s\n", strings.Join(names, ", "))
	}
	fmt.Fprintln(runner.Out, "Activity:")
	for _, event := range activity {
		fmt.Fprintf(runner.Out, "%s\t%s <%s>\t%s\n", event.CreatedAt.Local().Format(time.RFC3339), event.Actor.DisplayName, event.Actor.Email, event.Detail)
	}
	if len(comments) > 0 {
		fmt.Fprintln(runner.Out, "Comments:")
		for _, comment := range comments {
			fmt.Fprintf(runner.Out, "%s\t%s <%s>\t%s\n", comment.CreatedAt.Local().Format(time.RFC3339), comment.Author.DisplayName, comment.Author.Email, comment.Body)
		}
	}
	return nil
}

func (runner *Runner) createIssue(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues create")
	title := flags.String("title")
	description := flags.String("description")
	acceptanceNotes := flags.String("acceptance-notes")
	due := flags.String("due")
	milestone := flags.String("milestone")
	labels := flags.String("labels")
	status := flags.String("status")
	priority := flags.String("priority")
	assignee := flags.String("assignee")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*title) == "" || flags.NArg() != 0 {
		return errors.New("--title is required; positional arguments are not accepted")
	}
	if err := validateIssueFields(*status, *priority); err != nil {
		return err
	}
	if err := runner.readTextFiles(flags, issueTextSources...); err != nil {
		return err
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	assigneeID, err := runner.resolveAssignee(ctx, config, project.ID, *assignee)
	if err != nil {
		return err
	}
	dueAt, err := normalizeDueDate(*due)
	if err != nil {
		return err
	}
	milestoneID, labelIDs, err := runner.resolvePlanningFields(ctx, config, project.ID, *milestone, *labels)
	if err != nil {
		return err
	}
	input := map[string]any{"title": *title, "description": *description, "acceptanceNotes": *acceptanceNotes, "status": *status, "priority": *priority, "assigneeId": assigneeID, "dueAt": dueAt, "milestoneId": milestoneID, "labelIds": labelIDs}
	var result struct {
		Item issueSummary `json:"item"`
	}
	if done, err := runner.mutation(ctx, config, http.MethodPost, "/api/v1/projects/"+url.PathEscape(project.ID)+"/work-items", input, &result, *flags.Bool("json")); done || err != nil {
		return err
	}
	fmt.Fprintf(runner.Out, "Created #%d %s\n", result.Item.Number, result.Item.Title)
	return nil
}

// issueTextSources are the file flags of issues create and issues update.
var issueTextSources = []textSource{
	{"description", "description-file", issueTextLimit, true},
	{"acceptance-notes", "acceptance-notes-file", issueTextLimit, true},
}

func (runner *Runner) updateIssue(ctx context.Context, config Config, args []string) error {
	flags := newCommandFlags("issues update")
	number, ifVersion := flags.Int64("number"), flags.Int64("if-version")
	title := flags.String("title")
	description := flags.String("description")
	acceptanceNotes := flags.String("acceptance-notes")
	due := flags.String("due")
	milestone := flags.String("milestone")
	labels := flags.String("labels")
	status := flags.String("status")
	priority := flags.String("priority")
	assignee := flags.String("assignee")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *number < 1 || flags.NArg() != 0 {
		return errors.New("a positive --number is required; positional arguments are not accepted")
	}
	if err := runner.readTextFiles(flags, issueTextSources...); err != nil {
		return err
	}
	changed := map[string]bool{}
	flags.Visit(func(flagValue *flag.Flag) { changed[flagValue.Name] = true })
	if !changed["title"] && !changed["description"] && !changed["acceptance-notes"] && !changed["due"] && !changed["milestone"] && !changed["labels"] && !changed["status"] && !changed["priority"] && !changed["assignee"] {
		return errors.New("at least one issue field must be provided")
	}
	if changed["if-version"] && *ifVersion < 1 {
		return errors.New("--if-version must be a positive issue version from issues show --json")
	}
	statusValue, priorityValue := "backlog", "medium"
	if changed["status"] {
		statusValue = *status
	}
	if changed["priority"] {
		priorityValue = *priority
	}
	if err := validateIssueFields(statusValue, priorityValue); err != nil {
		return err
	}
	dueAt, err := normalizeDueDate(*due)
	if err != nil {
		return err
	}
	project, err := runner.scopedProject(ctx, config, flags)
	if err != nil {
		return err
	}
	// Servers before 0.2.0 replace every field, so the CLI sends the whole issue
	// to them; newer servers change only the fields sent.
	partial, version, err := runner.serverSupports(ctx, config, issueVersionsServer)
	if err != nil {
		return err
	}
	if changed["if-version"] {
		if err := newerServerError(partial, "--if-version", issueVersionsServer, config.Server, version); err != nil {
			return err
		}
	}
	issue, err := runner.resolveIssue(ctx, config, project, *number)
	if err != nil {
		return err
	}
	input := map[string]any{}
	for name, field := range map[string]struct {
		key   string
		value *string
	}{"title": {"title", title}, "description": {"description", description}, "acceptance-notes": {"acceptanceNotes", acceptanceNotes}, "status": {"status", status}, "priority": {"priority", priority}} {
		if changed[name] {
			input[field.key] = *field.value
		}
	}
	if changed["assignee"] {
		if input["assigneeId"], err = runner.resolveAssignee(ctx, config, project.ID, *assignee); err != nil {
			return err
		}
	}
	if changed["due"] {
		input["dueAt"] = dueAt
	}
	if changed["milestone"] || changed["labels"] {
		milestoneSelector, labelSelectors := "", ""
		if changed["milestone"] {
			milestoneSelector = *milestone
		}
		if changed["labels"] {
			labelSelectors = *labels
		}
		milestoneID, labelIDs, err := runner.resolvePlanningFields(ctx, config, project.ID, milestoneSelector, labelSelectors)
		if err != nil {
			return err
		}
		if changed["milestone"] {
			input["milestoneId"] = milestoneID
		}
		if changed["labels"] {
			input["labelIds"] = labelIDs
		}
	}
	if changed["if-version"] {
		input["ifVersion"] = *ifVersion
	}
	if !partial {
		input = wholeIssueUpdate(issue, input)
	}
	var result struct {
		Item issueSummary `json:"item"`
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/work-items/" + url.PathEscape(issue.ID)
	if done, err := runner.mutation(ctx, config, http.MethodPatch, path, input, &result, *flags.Bool("json")); done || err != nil {
		return err
	}
	fmt.Fprintf(runner.Out, "Updated #%d %s (%s, %s)\n", result.Item.Number, result.Item.Title, result.Item.Status, result.Item.Priority)
	return nil
}

// wholeIssueUpdate merges changes into every field of the issue as read, for a
// server that replaces every field. Planning fields are sent only when set, as
// servers before planning fields reject them.
func wholeIssueUpdate(issue *issueSummary, changes map[string]any) map[string]any {
	input := map[string]any{"title": issue.Title, "description": issue.Description, "status": issue.Status, "priority": issue.Priority, "assigneeId": issue.AssigneeID}
	if issue.AcceptanceNotes != "" {
		input["acceptanceNotes"] = issue.AcceptanceNotes
	}
	if issue.DueAt != "" {
		input["dueAt"] = issue.DueAt
	}
	if issue.MilestoneID != "" {
		input["milestoneId"] = issue.MilestoneID
	}
	if len(issue.Labels) > 0 {
		labelIDs := make([]string, len(issue.Labels))
		for index, label := range issue.Labels {
			labelIDs[index] = label.ID
		}
		input["labelIds"] = labelIDs
	}
	maps.Copy(input, changes)
	return input
}

// resolveIssue reads one issue by its project-local number.
func (runner *Runner) resolveIssue(ctx context.Context, config Config, project projectSummary, number int64) (*issueSummary, error) {
	var result struct {
		Item issueSummary `json:"item"`
	}
	path := "/api/v1/projects/" + url.PathEscape(project.ID) + "/work-items/by-number/" + strconv.FormatInt(number, 10)
	if err := runner.request(ctx, config, http.MethodGet, path, nil, &result); err != nil {
		return nil, issueLookupError(err, project, number)
	}
	return &result.Item, nil
}

// issueLookupError names a missing issue and its project, keeping the status.
func issueLookupError(err error, project projectSummary, number int64) error {
	var remote *responseError
	if errors.As(err, &remote) && remote.status == http.StatusNotFound {
		return &responseError{status: http.StatusNotFound, detail: fmt.Sprintf("issue #%d was not found in %s", number, project.Name)}
	}
	return err
}

func (runner *Runner) listIssueActivity(ctx context.Context, config Config, projectID, issueID string) ([]issueActivitySummary, error) {
	var result struct {
		Activity []issueActivitySummary `json:"activity"`
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/work-items/" + url.PathEscape(issueID) + "/activity"
	if err := runner.request(ctx, config, http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return result.Activity, nil
}

// resolveAssignee finds a project member by email or ID, or the signed-in user
// for me. none and unassigned select no one.
func (runner *Runner) resolveAssignee(ctx context.Context, config Config, projectID, selector string) (string, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" || strings.EqualFold(selector, "none") || strings.EqualFold(selector, "unassigned") {
		return "", nil
	}
	missing := fmt.Errorf("assignee %q is not an active project member", selector)
	if strings.EqualFold(selector, "me") {
		var me struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if err := runner.request(ctx, config, http.MethodGet, "/api/v1/me", nil, &me); err != nil {
			return "", err
		}
		selector, missing = me.User.ID, errors.New("you are not an active member of this project, so --assignee me cannot select you")
	}
	members, err := runner.listProjectMembers(ctx, config, projectID)
	if err != nil {
		return "", err
	}
	for _, member := range members {
		if member.User.ID == selector || strings.EqualFold(member.User.Email, selector) {
			return member.User.ID, nil
		}
	}
	return "", missing
}

func (runner *Runner) listProjectMembers(ctx context.Context, config Config, projectID string) ([]projectMemberSummary, error) {
	var result struct {
		Members []projectMemberSummary `json:"members"`
	}
	if err := runner.request(ctx, config, http.MethodGet, "/api/v1/projects/"+url.PathEscape(projectID)+"/members", nil, &result); err != nil {
		return nil, err
	}
	return result.Members, nil
}

func validateIssueFields(status, priority string) error {
	if status != "backlog" && status != "ready" && status != "in_progress" && status != "done" {
		return fmt.Errorf("invalid status %q", status)
	}
	if priority != "low" && priority != "medium" && priority != "high" && priority != "urgent" {
		return fmt.Errorf("invalid priority %q", priority)
	}
	return nil
}

func (runner *Runner) request(ctx context.Context, config Config, method, path string, body, output any) error {
	status, err := runner.requestStatus(ctx, config, method, path, body, output)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return &responseError{status: status, detail: fmt.Sprintf("server returned status %d", status)}
	}
	return nil
}

func (runner *Runner) requestStatus(ctx context.Context, config Config, method, path string, body, output any) (int, error) {
	var requestBody io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		requestBody = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, config.Server+path, requestBody)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if config.Token != "" {
		request.Header.Set("Authorization", "Bearer "+config.Token)
	}
	response, err := runner.doHTTP(runner.HTTPClient, request, "server")
	if err != nil {
		return 0, fmt.Errorf("connect to %s: %w", config.Server, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if response.StatusCode == http.StatusPreconditionRequired {
			return response.StatusCode, nil
		}
		var problem struct {
			Detail string `json:"detail"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&problem)
		if problem.Detail == "" {
			problem.Detail = response.Status
		}
		return response.StatusCode, &responseError{status: response.StatusCode, detail: problem.Detail}
	}
	if output != nil && response.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(output); err != nil {
			return response.StatusCode, fmt.Errorf("decode response: %w", err)
		}
	}
	return response.StatusCode, nil
}

func (runner *Runner) requireConfig(token bool) (Config, error) {
	config, err := runner.loadConfig()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, errors.New("no server configured; run s2d server <domain-or-IP>")
		}
		return Config{}, err
	}
	return checkedConfig(config, token)
}

func checkedConfig(config Config, token bool) (Config, error) {
	if config.Server == "" {
		return Config{}, errors.New("no server configured; run s2d server <domain-or-IP>")
	}
	if token && config.Token == "" {
		return Config{}, errors.New("not signed in; run s2d login")
	}
	return config, nil
}

func (runner *Runner) loadConfig() (Config, error) {
	path, err := runner.configPath()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	return config, nil
}

func (runner *Runner) saveConfig(config Config) error {
	path, err := runner.configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, _ := json.MarshalIndent(config, "", "  ")
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func (runner *Runner) configPath() (string, error) {
	if runner.ConfigPath != "" {
		return runner.ConfigPath, nil
	}
	if override := os.Getenv("S2D_CONFIG"); override != "" {
		return override, nil
	}
	directory, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "s2d", "config.json"), nil
}

func normalizeServerURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("server URL must be a valid http or https origin")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("server URL must not include credentials, a query, or a fragment")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("server URL must be an origin without a path")
	}
	parsed.Path = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func openBrowser(target string) error {
	name, arguments := browserCommandFor(runtime.GOOS, target)
	return browserCommand(name, arguments...).Start()
}

func browserCommandFor(goos, target string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{target}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default:
		return "xdg-open", []string{target}
	}
}
