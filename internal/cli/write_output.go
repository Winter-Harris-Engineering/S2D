package cli

import (
	"context"
	"encoding/json"
	"fmt"
)

// mutation prints the original API response in JSON mode, preserving all
// fields rather than reserializing the smaller human-display structs. done
// prevents a second success message. No follow-up read can hide a completed write.
func (runner *Runner) mutation(ctx context.Context, config Config, method, path string, input, output any, jsonOutput bool) (done bool, err error) {
	if !jsonOutput && output == nil {
		return false, runner.request(ctx, config, method, path, input, nil)
	}
	var raw json.RawMessage
	if err = runner.request(ctx, config, method, path, input, &raw); err != nil {
		return false, err
	}
	if jsonOutput {
		return true, runner.writeJSON(raw)
	}
	return false, json.Unmarshal(raw, output)
}

func (runner *Runner) deleted(jsonOutput bool, resource, projectID, id string, number int64, format string, args ...any) error {
	if jsonOutput {
		result := map[string]any{"deleted": true, "resource": resource, "projectId": projectID, "id": id}
		if number > 0 {
			result["number"] = number
		}
		return runner.writeJSON(result)
	}
	_, err := fmt.Fprintf(runner.Out, format, args...)
	return err
}

func (runner *Runner) updateResult(jsonOutput bool, current, target, status, format string, args ...any) error {
	if jsonOutput {
		return runner.writeJSON(map[string]string{"currentVersion": current, "targetVersion": target, "status": status})
	}
	_, err := fmt.Fprintf(runner.Out, format, args...)
	return err
}

// Retain HTTP status for --json errors without changing human error text.
type responseError struct {
	status int
	detail string
}

func (err *responseError) Error() string { return err.detail }
