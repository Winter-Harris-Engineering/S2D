package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"s2d/internal/auth"
	"s2d/internal/core"
)

// Build the actual previous schema without changing the global migration list or
// creating the current schema and merely relabeling it as an older database.
func schema7Store(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "schema7.db")
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(path)+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	store := &Store{db: db, now: func() time.Time { return time.Unix(1800000000, 0).UTC() }}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, item := range migrations[:7] {
		if _, err := db.Exec(item.sql); err != nil {
			t.Fatalf("create schema %d: %v", item.version, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, item.version, item.name, store.now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	assertSSOCount(t, store, "SELECT MAX(version) FROM schema_migrations", 7)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'sso_%'", 0)
	return store, path
}

// Fixtures write old schemas through the current store, which reads and writes
// each issue's version. beginCurrentIssueWrites adds that column for the
// fixture, and endCurrentIssueWrites removes it, so the migration under test
// starts from the old schema.
func beginCurrentIssueWrites(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`ALTER TABLE work_items ADD COLUMN version INTEGER NOT NULL DEFAULT 1`); err != nil {
		t.Fatal(err)
	}
}

func endCurrentIssueWrites(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`ALTER TABLE work_items DROP COLUMN version`); err != nil {
		t.Fatal(err)
	}
}

func snapshotSQLiteTables(t *testing.T, db *sql.DB, tables []string) map[string][][]any {
	t.Helper()
	result := make(map[string][][]any, len(tables))
	for _, table := range tables {
		rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(table, `"`, `""`) + `" ORDER BY rowid`)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			rows.Close()
			t.Fatal(err)
		}
		result[table] = nil
		for rows.Next() {
			values, destinations := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				destinations[i] = &values[i]
			}
			if err := rows.Scan(destinations...); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			for i, value := range values {
				if bytes, ok := value.([]byte); ok {
					values[i] = append([]byte(nil), bytes...)
				}
			}
			result[table] = append(result[table], values)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestMigrationsRetainAccountsSessionsAndProjectData(t *testing.T) {
	for _, version := range []int{7, 9} {
		t.Run(fmt.Sprintf("schema-%d", version), func(t *testing.T) { testRetainedMigrationData(t, version) })
	}
}

func testRetainedMigrationData(t *testing.T, version int) {
	ctx := context.Background()
	old, path := schema7Store(t)
	for _, migration := range migrations[7:version] {
		if _, err := old.db.Exec(migration.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := old.db.Exec(`INSERT INTO schema_migrations VALUES (?, ?, ?)`, migration.version, migration.name, old.now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	beginCurrentIssueWrites(t, old.db)

	password := "Existing migration password 123!"
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := old.BootstrapAdmin(ctx, "Breakglass", "admin@example.com", passwordHash)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := old.CreateUser(ctx, "Owner", "owner@example.com", passwordHash, core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	member, err := old.CreateUser(ctx, "Member", "member@example.com", passwordHash, core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := old.CreateUser(ctx, "Disabled", "disabled@example.com", passwordHash, core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if disabled, err = old.UpdateUser(ctx, disabled.ID, core.RoleUser, true); err != nil {
		t.Fatal(err)
	}
	for kind, user := range map[string]core.User{"browser": admin, "cli": owner} {
		if err := old.CreateSession(ctx, kind+"-hash", user.ID, kind, old.now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	org, err := old.CreateOrganization(ctx, "Engineering")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []core.User{owner, member} {
		if err := old.AddOrganizationMember(ctx, org.ID, user.ID); err != nil {
			t.Fatal(err)
		}
	}
	team, err := old.CreateTeam(ctx, org.ID, "Platform")
	if err != nil {
		t.Fatal(err)
	}
	if err := old.AddTeamMember(ctx, team.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	project, err := old.CreateProject(ctx, owner.ID, org.ID, false, "Existing project", "Keep all planning data")
	if err != nil {
		t.Fatal(err)
	}
	if err := old.SetProjectMember(ctx, project.ID, member.ID, core.ProjectViewer); err != nil {
		t.Fatal(err)
	}
	if err := old.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	label, err := old.CreateProjectLabel(ctx, project.ID, "Important", "#112233")
	if err != nil {
		t.Fatal(err)
	}
	due := old.now().Add(24 * time.Hour)
	milestone, err := old.CreateProjectMilestone(ctx, project.ID, "Release", "Existing milestone", &due)
	if err != nil {
		t.Fatal(err)
	}
	changes := core.WorkItemChanges{Title: "Existing issue", Description: "Retained description", AcceptanceNotes: "Retain every field", Status: core.WorkItemInProgress, Priority: core.WorkItemHigh, AssigneeID: member.ID, MilestoneID: milestone.ID, LabelIDs: []string{label.ID}, DueAt: &due}
	item, err := old.CreateWorkItemDetailed(ctx, project.ID, owner.ID, changes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.CreateWorkItemComment(ctx, project.ID, item.ID, member.ID, "Existing discussion"); err != nil {
		t.Fatal(err)
	}
	deleted, err := old.CreateWorkItemDetailed(ctx, project.ID, owner.ID, changes)
	if err != nil || deleted.Number != 2 {
		t.Fatalf("reserved issue = %+v, err = %v", deleted, err)
	}
	if err := old.DeleteWorkItem(ctx, project.ID, deleted.ID); err != nil {
		t.Fatal(err)
	}
	if err := old.RecordAudit(ctx, admin.ID, "project.created", "project", project.ID, project.Name, "Existing audit evidence"); err != nil {
		t.Fatal(err)
	}
	if err := old.CreateDeviceAuthorization(ctx, "device-hash", "CODE1234", "CLI", due); err != nil {
		t.Fatal(err)
	}
	if err := old.ApproveDeviceAuthorization(ctx, "CODE1234", owner.ID); err != nil {
		t.Fatal(err)
	}
	endCurrentIssueWrites(t, old.db)
	// Compare every column in every original application table, not just counts.
	tables := []string{"users", "sessions", "organizations", "organization_members", "teams", "team_members", "projects", "project_members", "project_team_access", "work_items", "work_item_activity", "project_labels", "project_milestones", "work_item_labels", "work_item_comments", "audit_events", "device_codes"}
	before := snapshotSQLiteTables(t, old.db, tables)
	// Migration 10 adds a false deletion marker to every retained audit event.
	for i := range before["audit_events"] {
		before["audit_events"][i] = append(before["audit_events"][i], int64(0))
	}
	for _, table := range tables {
		if len(before[table]) == 0 {
			t.Fatalf("retention fixture omitted %s", table)
		}
	}
	ledger := snapshotSQLiteTables(t, old.db, []string{"schema_migrations"})["schema_migrations"]
	now := old.now
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		t.Run(fmt.Sprintf("open-%d", pass), func(t *testing.T) {
			store, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			store.now = now
			assertSSOCount(t, store, "SELECT MAX(version) FROM schema_migrations", 13)
			assertSSOCount(t, store, "SELECT COUNT(*) FROM schema_migrations", 13)
			// Migration 13 appends each issue's version, starting at 1; nothing else changes.
			want := maps.Clone(before)
			want["work_items"] = nil
			for _, row := range before["work_items"] {
				want["work_items"] = append(want["work_items"], append(slices.Clone(row), int64(1)))
			}
			if got := snapshotSQLiteTables(t, store.db, tables); !reflect.DeepEqual(got, want) {
				for _, table := range tables {
					if !reflect.DeepEqual(got[table], want[table]) {
						t.Errorf("migration changed %s: got %#v, want %#v", table, got[table], want[table])
					}
				}
			}
			gotLedger := snapshotSQLiteTables(t, store.db, []string{"schema_migrations"})["schema_migrations"]
			if !reflect.DeepEqual(gotLedger[:version], ledger) {
				t.Fatal("migration rewrote previous migration records")
			}
			if err := store.Verify(ctx); err != nil {
				t.Fatal(err)
			}
			if required, err := store.SetupRequired(ctx); err != nil || required {
				t.Fatalf("setup after migration = %v, err = %v", required, err)
			}
			for _, user := range []core.User{admin, owner, member, disabled} {
				assertSSOAccount(t, store, user, passwordHash)
				if linked, err := store.HasSSOIdentity(ctx, user.ID); err != nil || linked {
					t.Fatalf("migration auto-linked local account: %v, err = %v", linked, err)
				}
			}
			authUser, err := store.UserByEmail(ctx, "ADMIN@example.com")
			if err != nil || !auth.CheckPassword(authUser.PasswordHash, password) {
				t.Fatalf("existing password no longer authenticates: %v", err)
			}
			for kind, user := range map[string]core.User{"browser": admin, "cli": owner} {
				if got, err := store.SessionUser(ctx, kind+"-hash"); err != nil || got != user {
					t.Fatalf("retained %s session = %+v, err = %v", kind, got, err)
				}
			}
			if got, err := store.ProjectForUser(ctx, project.ID, member.ID, false); err != nil || got.CurrentRole != core.ProjectEditor {
				t.Fatalf("retained effective team access = %+v, err = %v", got, err)
			}
			if cfg, err := store.SSOConfiguration(ctx); err != nil || !reflect.DeepEqual(cfg, core.SSOConfiguration{Cloud: core.AzurePublic}) {
				t.Fatalf("migration enabled SSO: %+v, err = %v", cfg, err)
			}
		})
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	store.now = now
	next, err := store.CreateWorkItemDetailed(ctx, project.ID, owner.ID, changes)
	if err != nil || next.Number != 3 {
		t.Fatalf("migration lost reserved issue number: %+v, err = %v", next, err)
	}
	if err := store.SaveSSOConfiguration(ctx, ssoConfigurationFixture()); err != nil {
		t.Fatal(err)
	}
	user, err := store.ResolveSSOIdentity(ctx, ssoIdentityFixture(), "", "revision-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSSOFlow(ctx, ssoFlowFixture(store, "persisted-state")); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopened.now = now
	assertSSOAccount(t, reopened, user, "")
	if cfg, err := reopened.SSOConfiguration(ctx); err != nil || !reflect.DeepEqual(cfg, ssoConfigurationFixture()) {
		t.Fatalf("persisted configuration = %+v, err = %v", cfg, err)
	}
	if got, err := reopened.ResolveSSOIdentity(ctx, ssoIdentityFixture(), "", "revision-1", ""); err != nil || got.ID != user.ID {
		t.Fatalf("persisted identity = %+v, err = %v", got, err)
	}
	if flow, err := reopened.ConsumeSSOFlow(ctx, "persisted-state"); err != nil || flow.Nonce != "nonce-persisted-state" {
		t.Fatalf("persisted flow = %+v, err = %v", flow, err)
	}
	if err := reopened.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestMigration8FailureRollsBackAndCanRetry(t *testing.T) {
	store, _ := schema7Store(t)
	ctx := context.Background()
	user, err := store.BootstrapAdmin(ctx, "Existing admin", "admin@example.com", "existing-hash")
	if err != nil {
		t.Fatal(err)
	}
	// Fail after creating all three tables, when recording the migration itself.
	if _, err := store.db.Exec(`CREATE TRIGGER fail_migration8 BEFORE INSERT ON schema_migrations WHEN NEW.version = 8 BEGIN SELECT RAISE(ABORT, 'injected migration ledger failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, store.db, store.now); err == nil || !strings.Contains(err.Error(), "injected migration ledger failure") {
		t.Fatalf("migration failure = %v", err)
	}
	assertSSOCount(t, store, "SELECT MAX(version) FROM schema_migrations", 7)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'sso_%'", 0)
	assertSSOAccount(t, store, user, "existing-hash")
	if _, err := store.db.Exec(`DROP TRIGGER fail_migration8`); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, store.db, store.now); err != nil {
		t.Fatal(err)
	}
	assertSSOCount(t, store, "SELECT MAX(version) FROM schema_migrations", 13)
	assertSSOAccount(t, store, user, "existing-hash")
	if err := store.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}
