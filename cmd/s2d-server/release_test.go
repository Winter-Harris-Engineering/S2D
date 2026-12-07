package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"s2d/internal/config"
	"s2d/internal/core"
	"s2d/internal/releases"
	"s2d/internal/store/sqlite"
)

func TestLogOutputKeepsReleaseResultsClean(t *testing.T) {
	if logOutput([]string{"release-version"}) != os.Stderr || logOutput([]string{"backup", "x"}) != os.Stdout || logOutput(nil) != os.Stdout {
		t.Fatal("release command diagnostics would mix with their results")
	}
}

func TestReleaseCommands(t *testing.T) {
	originalLoad, originalOpen, originalClient, originalOutput := loadSettings, openStore, releaseClient, releaseOutput
	t.Cleanup(func() {
		loadSettings, openStore, releaseClient, releaseOutput = originalLoad, originalOpen, originalClient, originalOutput
	})

	var fixture *httptest.Server
	fixture = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api := fixture.URL + "/api/v3/repos/team/"
		// Each list also has a newer CLI release, which is never a server release.
		server := fmt.Sprintf(`{"tag_name":"v99.0.0","assets":[{"name":"compose.yaml","url":%q}]}`, api+"s2d/releases/assets/1")
		old := `{"tag_name":"v0.0.1","assets":[{"name":"compose.yaml"}]}`
		cli := `{"tag_name":"cli-v100.0.0","assets":[{"name":"s2d-linux-amd64"}]}`
		switch r.URL.Path {
		case "/api/v3/repos/team/s2d/releases":
			fmt.Fprintf(w, "[%s,%s]", cli, server)
		case "/api/v3/repos/team/s2d/releases/tags/v99.0.0":
			fmt.Fprint(w, server)
		case "/api/v3/repos/team/s2d/releases/assets/1":
			fmt.Fprint(w, "services: {}\n")
		case "/api/v3/repos/team/old/releases":
			fmt.Fprintf(w, "[%s,%s]", cli, old)
		case "/api/v3/repos/team/old/releases/tags/v0.0.1":
			fmt.Fprint(w, old)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	releaseClient = func() *http.Client {
		client := releases.HTTPClient()
		client.Transport = fixture.Client().Transport
		return client
	}

	path := filepath.Join(t.TempDir(), "s2d.db")
	loadSettings = func() (config.Config, error) { return config.Config{DatabasePath: path}, nil }
	useRepository := func(repository string) {
		t.Helper()
		store, err := sqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if err := store.SaveUpdateSettings(context.Background(), core.UpdateSettings{Repository: repository, AutomaticChecks: true}); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	release := func(want int, args ...string) string {
		t.Helper()
		var output bytes.Buffer
		releaseOutput = &output
		if code := run(logger, args...); code != want {
			t.Fatalf("%v exit = %d, want %d; logs: %s", args, code, want, logs.String())
		}
		return output.String()
	}

	useRepository(fixture.URL + "/team/s2d")
	if got := release(0, "release-version"); got != "99.0.0\n" {
		t.Fatalf("newest server version = %q", got)
	}
	if got := release(0, "release-version", "99.0.0"); got != "99.0.0\n" {
		t.Fatalf("named version = %q", got)
	}
	if got := release(0, "release-asset", "compose.yaml", "99.0.0"); got != "services: {}\n" {
		t.Fatalf("compose asset = %q", got)
	}
	release(1, "release-asset", "update-s2d.sh", "99.0.0")
	release(2, "release-asset", "compose.yaml")
	release(2, "release-version", "99.0.0", "extra")

	useRepository(fixture.URL + "/team/old")
	release(1, "release-version")
	if !strings.Contains(logs.String(), "is older than this server") {
		t.Fatalf("an older server release was not refused: %s", logs.String())
	}
	if got := release(0, "release-version", "0.0.1"); got != "0.0.1\n" {
		t.Fatalf("explicit older version = %q", got)
	}

	useRepository(fixture.URL + "/team/missing")
	release(1, "release-version")
	useRepository("not a repository")
	release(1, "release-version")

	openStore = func(string) (*sqlite.Store, error) { return nil, errors.New("open failed") }
	release(1, "release-version")
	openStore = func(path string) (*sqlite.Store, error) {
		store, err := sqlite.Open(path)
		if err == nil {
			err = store.Close()
		}
		return store, err
	}
	release(1, "release-version")
}
