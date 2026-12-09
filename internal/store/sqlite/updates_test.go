package sqlite

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"s2d/internal/core"
)

func TestUpdateSettingsDefaultsAndRoundTrip(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	settings, err := store.UpdateSettings(ctx)
	if err != nil || settings.Repository != core.DefaultReleaseRepository || !settings.AutomaticChecks || len(settings.Token) != 0 {
		t.Fatalf("defaults = %+v, %v", settings, err)
	}
	saved := core.UpdateSettings{Repository: "https://ghes.example.com/team/s2d", AutomaticChecks: false, Token: []byte("sealed")}
	if err := store.SaveUpdateSettings(ctx, saved); err != nil {
		t.Fatal(err)
	}
	if got, err := store.UpdateSettings(ctx); err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("saved settings = %+v, %v", got, err)
	}
	saved.Token, saved.AutomaticChecks = nil, true
	if err := store.SaveUpdateSettings(ctx, saved); err != nil {
		t.Fatal(err)
	}
	if got, err := store.UpdateSettings(ctx); err != nil || len(got.Token) != 0 || !got.AutomaticChecks {
		t.Fatalf("cleared token = %+v, %v", got, err)
	}
	if _, err := store.db.Exec(`UPDATE update_settings SET automatic_checks = 2`); err == nil {
		t.Fatal("database accepted an invalid automatic check flag")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateSettings(ctx); err == nil {
		t.Fatal("a closed store read update settings")
	}
	if err := store.SaveUpdateSettings(ctx, saved); err == nil {
		t.Fatal("a closed store saved update settings")
	}
}

func TestMigration12PreservesExistingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s2d.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Return the database to schema 11, as a 0.1.0-candidate installation left it.
	if _, err := store.db.Exec(`DROP TABLE update_settings; DELETE FROM schema_migrations WHERE version = 12`); err != nil {
		t.Fatal(err)
	}
	user, err := store.BootstrapAdmin(ctx, "Existing admin", "admin@example.test", "retained-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, "retained-session", user.ID, "browser", store.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveGitHubConfiguration(ctx, core.GitHubConfiguration{Enabled: true, Mode: "public", ClientID: "Iv1.fixture", Secret: []byte("sealed"), Revision: "existing"}); err != nil {
		t.Fatal(err)
	}
	tables := []string{"users", "sessions", "github_configuration", "schema_migrations"}
	before := snapshotSQLiteTables(t, store.db, tables)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	assertSSOCount(t, upgraded, "SELECT MAX(version) FROM schema_migrations", 13)
	after := snapshotSQLiteTables(t, upgraded.db, tables[:3])
	if !reflect.DeepEqual(after, map[string][][]any{"users": before["users"], "sessions": before["sessions"], "github_configuration": before["github_configuration"]}) {
		t.Fatal("migration 12 changed existing users, sessions, or sign-in configuration")
	}
	settings, err := upgraded.UpdateSettings(ctx)
	if err != nil || settings.Repository != core.DefaultReleaseRepository || !settings.AutomaticChecks || !bytes.Equal(settings.Token, nil) {
		t.Fatalf("upgraded update settings = %+v, %v", settings, err)
	}
}
