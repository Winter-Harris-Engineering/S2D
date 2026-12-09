package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// APIError is serialized by the CLI entry point for native API commands and
// any action using --json. Human mode retains concise error messages.
type APIError struct {
	Status int    `json:"status,omitempty"`
	Detail string `json:"error"`
}

func (err *APIError) Error() string { return err.Detail }

func (runner *Runner) apiCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return &APIError{Detail: "usage: s2d api <get|post|patch|put|delete> <resource-path> [--data JSON]"}
	}
	method := strings.ToUpper(args[0])
	key := "api " + strings.ToLower(args[0])
	if _, ok := commandCatalog[key]; !ok {
		return &APIError{Detail: "method must be get, post, patch, put, or delete"}
	}
	flags := newCommandFlags(key)
	if err := flags.Parse(args[1:]); err != nil {
		return &APIError{Detail: err.Error()}
	}
	if flags.NArg() != 1 {
		return &APIError{Detail: "one resource path is required; run s2d " + key + " --help"}
	}
	path, err := apiPath(flags.Arg(0))
	if err != nil {
		return &APIError{Detail: err.Error()}
	}
	var body any
	if data := flags.String("data"); data != nil {
		if err := runner.readTextFiles(flags, textSource{"data", "data-file", apiBodyLimit, false}); err != nil {
			return &APIError{Detail: err.Error()}
		}
		if flagWasSet(flags.FlagSet, "data") && !json.Valid([]byte(*data)) {
			name := "--data"
			if flagWasSet(flags.FlagSet, "data-file") {
				name = "--data-file"
			}
			return &APIError{Detail: name + " must be valid JSON"}
		}
		if flagWasSet(flags.FlagSet, "data") {
			body = json.RawMessage(*data)
		}
	}
	config, err := runner.requireConfig(true)
	if err != nil {
		return &APIError{Detail: err.Error()}
	}
	var result json.RawMessage
	status, err := runner.requestStatus(ctx, config, method, path, body, &result)
	if err != nil {
		return &APIError{Status: status, Detail: err.Error()}
	}
	if status < 200 || status >= 300 {
		return &APIError{Status: status, Detail: http.StatusText(status)}
	}
	if status == http.StatusNoContent {
		result = json.RawMessage("null")
	}
	if _, err := fmt.Fprintln(runner.Out, string(result)); err != nil {
		return &APIError{Detail: err.Error()}
	}
	return nil
}

var errAPIPathForm = errors.New("path must be relative to /api/v1, such as projects/PROJECT_ID")

// apiPath resolves a resource path relative to /api/v1. The leading slash is
// optional because Git Bash and other MSYS shells on Windows rewrite an
// argument that starts with one into a file path before the CLI receives it.
func apiPath(value string) (string, error) {
	if isWindowsFilePath(value) {
		return "", fmt.Errorf("path %q is a Windows file path; Git Bash rewrites arguments that start with /, so omit the leading slash, as in projects/PROJECT_ID", value)
	}
	if !strings.HasPrefix(value, "/") {
		relative, err := url.Parse(value)
		if value == "" || err != nil || relative.Scheme != "" {
			return "", errAPIPathForm
		}
		value = "/" + value
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "\\#\r\n") || parsed == nil || parsed.IsAbs() || parsed.Host != "" || parsed.Fragment != "" {
		return "", errAPIPathForm
	}
	if strings.HasPrefix(parsed.Path, "/api/") {
		return "", errors.New("omit /api/v1 from the path")
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment == "." || segment == ".." {
			return "", errors.New("path must not contain dot segments")
		}
	}
	return "/api/v1" + value, nil
}

// isWindowsFilePath reports a drive-letter path such as
// C:/Program Files/Git/projects, which Git Bash passes for /projects.
func isWindowsFilePath(value string) bool {
	drive := len(value) >= 3 && (('A' <= value[0] && value[0] <= 'Z') || ('a' <= value[0] && value[0] <= 'z'))
	return drive && value[1] == ':' && (value[2] == '/' || value[2] == '\\')
}
