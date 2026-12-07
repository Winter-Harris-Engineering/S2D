package main

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"s2d/internal/config"
	"s2d/internal/store/sqlite"
)

func TestRunDatabaseOperations(t *testing.T) {
	originalLoad, originalOpen, originalRestore := loadSettings, openStore, restoreStore
	t.Cleanup(func() { loadSettings, openStore, restoreStore = originalLoad, originalOpen, originalRestore })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	directory := t.TempDir()
	settings := config.Config{DatabasePath: filepath.Join(directory, "s2d.db")}
	loadSettings = func() (config.Config, error) { return settings, nil }

	if code := run(logger, "serve", "extra"); code != 2 {
		t.Fatalf("serve usage code = %d", code)
	}
	if code := run(logger, "unknown"); code != 2 {
		t.Fatalf("operation usage code = %d", code)
	}
	restoreStore = func(string, string) error { return errors.New("restore failed") }
	if code := run(logger, "restore", "backup.db"); code != 1 {
		t.Fatalf("restore failure code = %d", code)
	}
	restoreStore = func(source, destination string) error {
		if source != "backup.db" || destination != settings.DatabasePath {
			t.Fatalf("restore paths = %q, %q", source, destination)
		}
		return nil
	}
	if code := run(logger, "restore", "backup.db"); code != 0 {
		t.Fatalf("restore success code = %d", code)
	}

	openStore = func(string) (*sqlite.Store, error) { return nil, errors.New("open failed") }
	if code := run(logger, "backup", filepath.Join(directory, "failed.db")); code != 1 {
		t.Fatalf("backup open code = %d", code)
	}
	openStore = originalOpen
	existing := filepath.Join(directory, "existing.db")
	if err := os.WriteFile(existing, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(logger, "backup", existing); code != 1 {
		t.Fatalf("backup failure code = %d", code)
	}
	backup := filepath.Join(directory, "backup.db")
	if code := run(logger, "backup", backup); code != 0 {
		t.Fatalf("backup success code = %d", code)
	}
	if stat, err := os.Stat(backup); err != nil || stat.Size() == 0 {
		t.Fatalf("backup stat = %+v, err = %v", stat, err)
	}
}
