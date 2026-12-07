package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"s2d/internal/config"
	"s2d/internal/store/sqlite"
)

func TestRunAndMain(t *testing.T) {
	originalLoad, originalOpen, originalHandler := loadSettings, openStore, newHandler
	originalListen, originalShutdown, originalNotify, originalExit := listenAndServe, shutdownServer, notifyContext, exit
	originalRequired := setupRequired
	t.Cleanup(func() {
		loadSettings, openStore, newHandler = originalLoad, originalOpen, originalHandler
		listenAndServe, shutdownServer, notifyContext, exit = originalListen, originalShutdown, originalNotify, originalExit
		setupRequired = originalRequired
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	loadSettings = func() (config.Config, error) { return config.Config{}, errors.New("bad config") }
	if code := run(logger); code != 1 {
		t.Fatalf("config code=%d", code)
	}
	loadSettings = func() (config.Config, error) {
		return config.Config{Address: "127.0.0.1:0", DatabasePath: filepath.Join(t.TempDir(), "s2d.db"), PublicURL: "http://localhost:8080"}, nil
	}
	openStore = func(string) (*sqlite.Store, error) { return nil, errors.New("open failed") }
	if code := run(logger); code != 1 {
		t.Fatalf("database code=%d", code)
	}

	openStore = originalOpen
	setupRequired = func(*sqlite.Store, context.Context) (bool, error) { return false, errors.New("setup check failed") }
	if code := run(logger); code != 1 {
		t.Fatalf("setup check code=%d", code)
	}
	setupRequired = originalRequired

	newHandler = originalHandler
	listenAndServe = func(*http.Server) error { return http.ErrServerClosed }
	notifyContext = originalNotify
	if code := run(logger); code != 0 {
		t.Fatalf("server closed code=%d", code)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	notifyContext = func(context.Context, ...os.Signal) (context.Context, context.CancelFunc) {
		return canceled, func() {}
	}
	shutdownServer = func(*http.Server, context.Context) error { return errors.New("shutdown failed") }
	listenAndServe = func(*http.Server) error { return errors.New("listen failed") }
	if code := run(logger); code != 1 {
		t.Fatalf("listen code=%d", code)
	}

	loadSettings = func() (config.Config, error) { return config.Config{}, errors.New("main failure") }
	t.Setenv("S2D_LOG_LEVEL", "debug")
	exited := -1
	exit = func(code int) { exited = code }
	main()
	if exited != 1 {
		t.Fatalf("main exit=%d", exited)
	}
}

func TestPrepareSetup(t *testing.T) {
	originalRequired, originalToken, originalOutput := setupRequired, newSetupToken, setupOutput
	t.Cleanup(func() { setupRequired, newSetupToken, setupOutput = originalRequired, originalToken, originalOutput })
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	setupOutput = &logs
	const preset = "preset-setup-token-123"

	setupRequired = func(*sqlite.Store, context.Context) (bool, error) { return false, nil }
	if token, err := prepareSetup(logger, nil, preset); token != "" || err != nil {
		t.Fatalf("completed setup token=%q err=%v", token, err)
	}

	setupRequired = func(*sqlite.Store, context.Context) (bool, error) { return true, nil }
	if token, err := prepareSetup(logger, nil, preset); token != preset || err != nil {
		t.Fatalf("configured token=%q err=%v", token, err)
	}
	if strings.Contains(logs.String(), preset) || strings.Contains(logs.String(), "S2D setup token:") {
		t.Fatalf("a configured setup token was written to the log: %s", logs.String())
	}
	logs.Reset()

	token, err := prepareSetup(logger, nil, "")
	if err != nil || len(token) != 32 {
		t.Fatalf("generated token=%q err=%v", token, err)
	}
	// The JSON record is unchanged for log tooling, and a plain line follows it.
	lines := strings.Split(strings.TrimSuffix(logs.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"setup_token":"`+token+`"`) || lines[1] != "S2D setup token: "+token {
		t.Fatalf("generated token log = %q", logs.String())
	}
	logs.Reset()

	newSetupToken = func(int) (string, string, error) { return "", "", errors.New("entropy failure") }
	if _, err := prepareSetup(logger, nil, ""); err == nil || strings.Contains(logs.String(), "S2D setup token:") {
		t.Fatalf("token generation failure err=%v log=%q", err, logs.String())
	}
}
