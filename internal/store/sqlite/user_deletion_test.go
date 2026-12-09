package sqlite

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"s2d/internal/core"
)

func TestDeleteUserRetainsHistoryAndAllowsFreshSSO(t *testing.T) {
	ctx := context.Background()
	s := ssoTestStore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, err := s.BootstrapAdmin(ctx, "Admin", "admin@example.com", "hash")
	must(err)
	user, err := s.CreateUser(ctx, "Original", "entra@example.com", "password-hash", core.RoleUser)
	must(err)
	org, err := s.CreateOrganization(ctx, "Engineering")
	must(err)
	must(s.AddOrganizationMember(ctx, org.ID, user.ID))
	team, err := s.CreateTeam(ctx, org.ID, "Team")
	must(err)
	must(s.AddTeamMember(ctx, team.ID, user.ID))
	project, err := s.CreateProject(ctx, admin.ID, org.ID, true, "Project", "")
	must(err)
	must(s.SetProjectMember(ctx, project.ID, user.ID, core.ProjectEditor))
	label, err := s.CreateProjectLabel(ctx, project.ID, "Retained", "#123456")
	must(err)
	milestone, err := s.CreateProjectMilestone(ctx, project.ID, "Release", "", nil)
	must(err)
	item, err := s.CreateWorkItemDetailed(ctx, project.ID, user.ID, core.WorkItemChanges{Title: "Retained issue", Description: "Details", AcceptanceNotes: "Acceptance", Status: core.WorkItemReady, Priority: core.WorkItemHigh, AssigneeID: user.ID, MilestoneID: milestone.ID, LabelIDs: []string{label.ID}})
	must(err)
	comment, err := s.CreateWorkItemComment(ctx, project.ID, item.ID, user.ID, "Retained discussion")
	must(err)
	must(s.RecordAudit(ctx, user.ID, "project.updated", "project", project.ID, project.Name, "Historical action"))
	must(s.RecordAudit(ctx, "", "system.started", "system", "", "", "System event"))
	for _, kind := range []string{"browser", "cli"} {
		must(s.CreateSession(ctx, kind, user.ID, kind, s.now().Add(time.Hour)))
	}
	must(s.CreateDeviceAuthorization(ctx, "device", "CODE1234", "CLI", s.now().Add(time.Hour)))
	must(s.ApproveDeviceAuthorization(ctx, "CODE1234", user.ID))
	identity := ssoIdentityFixture()
	_, err = s.ResolveSSOIdentity(ctx, identity, user.ID, "revision-1", "browser")
	must(err)
	for _, state := range []string{"link", "session", "unrelated"} {
		flow := ssoFlowFixture(s, state)
		if state == "link" {
			flow.LinkUserID = user.ID
		}
		if state == "session" {
			flow.SessionHash = "browser"
		}
		must(s.CreateSSOFlow(ctx, flow))
	}
	must(s.DeleteUser(ctx, user.ID, admin.ID))
	for _, table := range []string{"sessions", "organization_members", "team_members", "project_members", "sso_identities"} {
		assertSSOCount(t, s, "SELECT COUNT(*) FROM "+table+" WHERE user_id = ?", 0, user.ID)
	}
	assertSSOCount(t, s, "SELECT COUNT(*) FROM users WHERE email = ?", 0, user.Email)
	assertSSOCount(t, s, "SELECT COUNT(*) FROM device_codes", 0)
	assertSSOCount(t, s, "SELECT COUNT(*) FROM sso_flows", 1)
	for _, kind := range []string{"browser", "cli"} {
		if _, err := s.SessionUser(ctx, kind); !errors.Is(err, core.ErrUnauthorized) {
			t.Fatalf("old session: %v", err)
		}
	}
	for _, detailed := range []bool{false, true} {
		var items []core.WorkItem
		if detailed {
			items, err = s.ListWorkItemsDetailed(ctx, project.ID)
		} else {
			items, err = s.ListWorkItems(ctx, project.ID)
		}
		must(err)
		if len(items) != 1 || items[0].ID != item.ID || items[0].CreatorID != "" || items[0].AssigneeID != "" || items[0].Description != "Details" {
			t.Fatalf("retained issues: %+v", items)
		}
		if detailed && (items[0].AcceptanceNotes != "Acceptance" || items[0].MilestoneID != milestone.ID || len(items[0].Labels) != 1) {
			t.Fatalf("retained planning: %+v", items)
		}
	}
	comments, err := s.ListWorkItemComments(ctx, project.ID, item.ID)
	must(err)
	if len(comments) != 1 || comments[0].ID != comment.ID || comments[0].Body != comment.Body || comments[0].Author.ID != "" || comments[0].Author.DisplayName != "Deleted user" || !comments[0].Author.Disabled {
		t.Fatalf("comments: %+v", comments)
	}
	activity, err := s.ListWorkItemActivity(ctx, project.ID, item.ID)
	must(err)
	if len(activity) != 1 || activity[0].Actor.DisplayName != "Deleted user" || activity[0].Actor.ID != "" {
		t.Fatalf("activity: %+v", activity)
	}
	events, err := s.ListAudit(ctx)
	must(err)
	if len(events) != 3 {
		t.Fatalf("audit: %+v", events)
	}
	for _, event := range events {
		switch event.Action {
		case "system.started":
			if event.Actor != nil {
				t.Fatal("system misattributed")
			}
		case "project.updated":
			if event.Actor == nil || event.Actor.DisplayName != "Deleted user" || event.Actor.ID != "" {
				t.Fatal("deleted actor misattributed")
			}
		case "user.deleted":
			if event.Actor == nil || event.Actor.ID != admin.ID || event.TargetID != user.ID {
				t.Fatal("deletion audit missing")
			}
		}
	}
	fresh, err := s.ResolveSSOIdentity(ctx, identity, "", "revision-1", "")
	must(err)
	if fresh.ID == user.ID || fresh.Role != core.RoleUser || fresh.Email != user.Email {
		t.Fatalf("fresh user: %+v", fresh)
	}
	assertSSOAccount(t, s, fresh, "")
	for _, table := range []string{"organization_members", "team_members", "project_members"} {
		assertSSOCount(t, s, "SELECT COUNT(*) FROM "+table+" WHERE user_id = ?", 0, fresh.ID)
	}
	if err := s.DeleteWorkItemComment(ctx, project.ID, item.ID, comment.ID, fresh.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("new user inherited authorship: %v", err)
	}
	must(s.Verify(ctx))
}

func TestDeleteUserGuardsAndAtomicRollback(t *testing.T) {
	ctx := context.Background()
	s := ssoTestStore(t)
	admin, _ := s.BootstrapAdmin(ctx, "Admin", "admin@test.com", "hash")
	user, _ := s.CreateUser(ctx, "User", "user@test.com", "hash", core.RoleUser)
	if err := s.DeleteUser(ctx, admin.ID, admin.ID); !errors.Is(err, core.ErrDeleteSelf) {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, admin.ID, user.ID); !errors.Is(err, core.ErrLastActiveAdmin) {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, "missing", admin.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatal(err)
	}
	org, _ := s.CreateOrganization(ctx, "Org")
	if err := s.AddOrganizationMember(ctx, org.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateProject(ctx, user.ID, org.ID, false, "Owned", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, user.ID, admin.ID); !errors.Is(err, core.ErrUserOwnsProjects) {
		t.Fatal(err)
	}
	if err := s.AddOrganizationMember(ctx, org.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.TransferProjectOwner(ctx, project.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, "retained", user.ID, "browser", s.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	tables := []string{"users", "sessions", "organization_members", "project_members", "audit_events"}
	before := snapshotSQLiteTables(t, s.db, tables)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_delete_audit BEFORE INSERT ON audit_events WHEN NEW.action='user.deleted' BEGIN SELECT RAISE(ABORT,'audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, user.ID, admin.ID); err == nil || !strings.Contains(err.Error(), "audit failure") {
		t.Fatalf("audit error: %v", err)
	}
	if got := snapshotSQLiteTables(t, s.db, tables); !reflect.DeepEqual(got, before) {
		t.Fatal("failed audit partially deleted account")
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_delete_audit`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, user.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	for _, disabled := range []bool{false, true} {
		other, err := s.CreateUser(ctx, "Other", "other@test.com", "hash", core.RoleAdmin)
		if err != nil {
			t.Fatal(err)
		}
		if disabled {
			if _, err = s.UpdateUser(ctx, other.ID, core.RoleAdmin, true); err != nil {
				t.Fatal(err)
			}
		}
		if err = s.DeleteUser(ctx, other.ID, admin.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeleteUserDatabaseFailures(t *testing.T) {
	stages := []string{"begin", "user", "admins", "owner", "flows", "assignments", "history", "delete", "audit", "commit"}
	for stop, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			s, mock := faultStore(t)
			begin := mock.ExpectBegin()
			if stop == 0 {
				begin.WillReturnError(databaseFault)
			} else {
				query := mock.ExpectQuery("SELECT id, email, display_name, role, disabled, created_at FROM users").WithArgs("target")
				if stop == 1 {
					query.WillReturnError(databaseFault)
				} else {
					query.WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}).AddRow("target", "user@test.com", "User", "admin", 0, 0))
					q := mock.ExpectQuery("SELECT COUNT")
					if stop == 2 {
						q.WillReturnError(databaseFault)
					} else {
						q.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
						owner := mock.ExpectQuery("SELECT EXISTS").WithArgs("target")
						if stop == 3 {
							owner.WillReturnError(databaseFault)
						} else {
							owner.WillReturnRows(sqlmock.NewRows([]string{"owns"}).AddRow(false))
							for i, sql := range []string{"DELETE FROM sso_flows", "UPDATE work_items", "UPDATE audit_events", "DELETE FROM users", "INSERT INTO audit_events"} {
								op := mock.ExpectExec(sql)
								if stop == i+4 {
									op.WillReturnError(databaseFault)
									break
								}
								op.WillReturnResult(sqlmock.NewResult(0, 1))
							}
							if stop == 9 {
								mock.ExpectCommit().WillReturnError(databaseFault)
							}
						}
					}
				}
				if stop != 9 {
					mock.ExpectRollback()
				}
			}
			if err := s.DeleteUser(context.Background(), "target", "actor"); !errors.Is(err, databaseFault) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestUserDeletionMigrationFailureRollsBackAndRetries(t *testing.T) {
	s, _ := schema7Store(t)
	ctx := context.Background()
	for _, m := range migrations[7:9] {
		if _, err := s.db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO schema_migrations VALUES (?,?,?)`, m.version, m.name, s.now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	beginCurrentIssueWrites(t, s.db)
	admin, err := s.BootstrapAdmin(ctx, "Admin", "admin@test.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	org, err := s.CreateOrganization(ctx, "Org")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateProject(ctx, admin.ID, org.ID, true, "Project", "")
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.CreateWorkItemDetailed(ctx, project.ID, admin.ID, core.WorkItemChanges{Title: "Keep", Status: core.WorkItemReady, Priority: core.WorkItemMedium})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateWorkItemComment(ctx, project.ID, item.ID, admin.ID, "Preserve"); err != nil {
		t.Fatal(err)
	}
	endCurrentIssueWrites(t, s.db)
	tables := []string{"work_items", "work_item_activity", "work_item_comments", "projects", "schema_migrations"}
	before := snapshotSQLiteTables(t, s.db, tables)
	if _, err = s.db.Exec(`CREATE TRIGGER fail_migration10 BEFORE INSERT ON schema_migrations WHEN NEW.version=10 BEGIN SELECT RAISE(ABORT,'migration failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err = applyMigrations(ctx, s.db, s.now); err == nil {
		t.Fatal("migration unexpectedly succeeded")
	}
	if got := snapshotSQLiteTables(t, s.db, tables); !reflect.DeepEqual(got, before) {
		t.Fatal("failed migration changed data")
	}
	assertSSOCount(t, s, "SELECT COUNT(*) FROM pragma_table_info('audit_events') WHERE name='actor_deleted'", 0)
	if _, err = s.db.Exec(`DROP TRIGGER fail_migration10`); err != nil {
		t.Fatal(err)
	}
	if err = applyMigrations(ctx, s.db, s.now); err != nil {
		t.Fatal(err)
	}
	// Migration 13 later appends each issue's version, starting at 1.
	retained := [][]any{}
	for _, row := range before["work_items"] {
		retained = append(retained, append(slices.Clone(row), int64(1)))
	}
	if got := snapshotSQLiteTables(t, s.db, tables[:4]); !reflect.DeepEqual(got, map[string][][]any{"work_items": retained, "work_item_activity": before["work_item_activity"], "work_item_comments": before["work_item_comments"], "projects": before["projects"]}) {
		t.Fatal("retry lost data")
	}
	if err = s.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}
