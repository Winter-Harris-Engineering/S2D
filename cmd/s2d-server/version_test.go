package main

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"s2d/internal/config"
	"s2d/internal/core"
)

func TestVersionDoesNotRequireServerConfiguration(t *testing.T) {
	previous := loadSettings
	t.Cleanup(func() { loadSettings = previous })
	loadSettings = func() (config.Config, error) { return config.Config{}, errors.New("configuration unavailable") }
	output := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(output, nil))
	if code := run(logger, "version"); code != 0 {
		t.Fatalf("version exit = %d", code)
	}
	if !strings.Contains(output.String(), fmt.Sprintf(`"version":"%s"`, core.Version)) {
		t.Fatalf("version output = %q", output.String())
	}
}
