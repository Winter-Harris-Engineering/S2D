package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"s2d/internal/cli"
)

func TestAPICommandErrorIsJSONOnStderr(t *testing.T) {
	previous := newCLI
	t.Cleanup(func() { newCLI = previous })
	newCLI = func() commandRunner {
		return fakeRunner{err: &cli.APIError{Status: 403, Detail: "permission required"}}
	}
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"api", "get", "/admin/users"}, &stderr); code != 1 {
		t.Fatalf("exit code = %d", code)
	}
	var result struct {
		Status int    `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &result); err != nil || result.Status != 403 || result.Error != "permission required" {
		t.Fatalf("stderr = %q, err = %v", stderr.String(), err)
	}
}
