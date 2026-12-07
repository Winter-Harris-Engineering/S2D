package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

var databaseFault = errors.New("database fault")

func faultStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	store := &Store{db: database, now: func() time.Time { return time.Unix(1000, 0).UTC() }}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = database.Close()
	})
	return store, mock
}

func oneColumn() *sqlmock.Rows { return sqlmock.NewRows([]string{"bad"}).AddRow("value") }

func expectError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestBootstrapAdminDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("count", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT COUNT").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.BootstrapAdmin(ctx, "Admin", "admin@example.com", "hash")
		expectError(t, err)
	})
	t.Run("insert", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectExec("INSERT INTO users").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.BootstrapAdmin(ctx, "Admin", "admin@example.com", "hash")
		expectError(t, err)
	})
	t.Run("commit", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectExec("INSERT INTO users").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit().WillReturnError(databaseFault)
		_, err := store.BootstrapAdmin(ctx, "Admin", "admin@example.com", "hash")
		expectError(t, err)
	})
}

func TestQueryScanFaults(t *testing.T) {
	ctx := context.Background()
	checks := []struct {
		name  string
		query string
		call  func(*Store) error
	}{
		{"users", "SELECT id, email, display_name, role, disabled, created_at FROM users", func(store *Store) error { _, err := store.ListUsers(ctx); return err }},
		{"organizations", "SELECT o.id, o.name, o.slug", func(store *Store) error { _, err := store.ListOrganizations(ctx, "u", false); return err }},
		{"organization users", "SELECT u.id", func(store *Store) error { _, err := store.listOrganizationUsers(ctx, "SELECT u.id"); return err }},
		{"teams", "SELECT t.id", func(store *Store) error { _, err := store.ListTeams(ctx, "u", false); return err }},
		{"organization teams", "SELECT id, organization_id", func(store *Store) error { _, err := store.ListOrganizationTeams(ctx, "o"); return err }},
		{"team members", "SELECT u.id", func(store *Store) error { _, err := store.ListTeamMembers(ctx, "t"); return err }},
		{"projects", "SELECT p.id", func(store *Store) error { _, err := store.ListProjects(ctx, "u", false); return err }},
		{"organization projects", "SELECT p.id", func(store *Store) error { _, err := store.ListOrganizationProjects(ctx, "o", "u", false); return err }},
		{"project members", "SELECT u.id", func(store *Store) error { _, err := store.ListProjectMembers(ctx, "p"); return err }},
		{"project teams", "SELECT t.id", func(store *Store) error { _, err := store.ListProjectTeams(ctx, "p"); return err }},
		{"work items", "SELECT id, project_id", func(store *Store) error { _, err := store.ListWorkItems(ctx, "p"); return err }},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectQuery(check.query).WillReturnRows(oneColumn())
			expectError(t, check.call(store))
		})
	}

	t.Run("direct project members scanner", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT u.id").WillReturnRows(oneColumn())
		_, err := store.ListDirectProjectMembers(ctx, "p")
		expectError(t, err)
	})
	t.Run("activity scanner", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		mock.ExpectQuery("SELECT a.id").WillReturnRows(oneColumn())
		_, err := store.ListWorkItemActivity(ctx, "p", "i")
		expectError(t, err)
	})
	t.Run("session scanner", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT token_hash").WillReturnRows(oneColumn())
		_, err := store.ListSessions(ctx, "u", "s")
		expectError(t, err)
	})
	t.Run("organization reload", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("UPDATE organizations").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT id, name, slug").WillReturnError(databaseFault)
		_, err := store.UpdateOrganization(ctx, "o", "Name")
		expectError(t, err)
	})
	t.Run("admin projects", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("COALESCE").WillReturnRows(sqlmock.NewRows([]string{"id", "organization_id", "name", "slug", "description", "owner_id", "role", "created_at"}))
		projects, err := store.ListProjects(ctx, "u", true)
		if err != nil || len(projects) != 0 {
			t.Fatalf("projects=%v err=%v", projects, err)
		}
	})
	t.Run("activity query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		mock.ExpectQuery("SELECT a.id").WillReturnError(databaseFault)
		_, err := store.ListWorkItemActivity(ctx, "p", "i")
		expectError(t, err)
	})
}

func TestOrganizationMembershipDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	emptyUsers := sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"})
	t.Run("direct members", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT DISTINCT u.id").WillReturnRows(emptyUsers)
		mock.ExpectQuery("FROM organization_members").WillReturnError(databaseFault)
		_, err := store.ListOrganizationMemberships(ctx, "o")
		expectError(t, err)
	})
	t.Run("teams query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT DISTINCT u.id").WillReturnRows(emptyUsers)
		mock.ExpectQuery("FROM organization_members").WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}))
		mock.ExpectQuery("SELECT tm.user_id").WillReturnError(databaseFault)
		_, err := store.ListOrganizationMemberships(ctx, "o")
		expectError(t, err)
	})
	t.Run("teams scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT DISTINCT u.id").WillReturnRows(emptyUsers)
		mock.ExpectQuery("FROM organization_members").WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}))
		mock.ExpectQuery("SELECT tm.user_id").WillReturnRows(oneColumn())
		_, err := store.ListOrganizationMemberships(ctx, "o")
		expectError(t, err)
	})
}

func TestUpdatePasswordDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("update", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE users SET password_hash").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.UpdatePassword(ctx, "u", "h", "s"))
	})
	t.Run("sessions", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("UPDATE users SET password_hash").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM sessions").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.UpdatePassword(ctx, "u", "h", "s"))
	})
}

func TestUpdateUserDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name     string
		role     core.Role
		disabled bool
		prepare  func(sqlmock.Sqlmock)
	}{
		{"missing", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnError(sql.ErrNoRows)
		}},
		{"lookup", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnError(databaseFault)
		}},
		{"admin count", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("admin", 0))
			mock.ExpectQuery("SELECT COUNT").WillReturnError(databaseFault)
		}},
		{"preserve memberships", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("admin", 0))
			mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
			mock.ExpectExec("INSERT OR IGNORE INTO organization_members").WillReturnError(databaseFault)
		}},
		{"update", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("user", 0))
			mock.ExpectExec("UPDATE users SET role").WillReturnError(databaseFault)
		}},
		{"delete sessions", core.RoleUser, true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("user", 0))
			mock.ExpectExec("UPDATE users SET role").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("DELETE FROM sessions").WillReturnError(databaseFault)
		}},
		{"clear assignments", core.RoleUser, true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("user", 0))
			mock.ExpectExec("UPDATE users SET role").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("DELETE FROM sessions").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
		}},
		{"commit", core.RoleUser, false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT role, disabled").WillReturnRows(sqlmock.NewRows([]string{"role", "disabled"}).AddRow("user", 0))
			mock.ExpectExec("UPDATE users SET role").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit().WillReturnError(databaseFault)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectBegin()
			test.prepare(mock)
			if test.name != "commit" {
				mock.ExpectRollback()
			}
			_, err := store.UpdateUser(ctx, "u", test.role, test.disabled)
			expectError(t, err)
		})
	}
}

func TestMembershipRemovalDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("organization delete", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM organization_members").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.RemoveOrganizationMember(ctx, "o", "u"))
	})
	t.Run("organization missing", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM organization_members").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()
		expectError(t, store.RemoveOrganizationMember(ctx, "o", "u"))
	})

	teamTests := []struct {
		name    string
		prepare func(sqlmock.Sqlmock)
	}{
		{"missing team", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnError(sql.ErrNoRows)
		}},
		{"team lookup", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnError(databaseFault)
		}},
		{"delete", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
			mock.ExpectExec("DELETE FROM team_members").WillReturnError(databaseFault)
		}},
		{"missing membership", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
			mock.ExpectExec("DELETE FROM team_members").WillReturnResult(sqlmock.NewResult(0, 0))
		}},
		{"clear assignments", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
			mock.ExpectExec("DELETE FROM team_members").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
		}},
		{"finalize", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
			mock.ExpectExec("DELETE FROM team_members").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
		}},
	}
	for _, test := range teamTests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectBegin()
			test.prepare(mock)
			mock.ExpectRollback()
			expectError(t, store.RemoveTeamMember(ctx, "t", "u"))
		})
	}
}

func TestFinalizeOrganizationExitDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		prepare func(sqlmock.Sqlmock)
	}{
		{"missing user", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"member"}).AddRow(0))
			mock.ExpectQuery("SELECT role FROM users").WillReturnError(sql.ErrNoRows)
		}},
		{"user lookup", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"member"}).AddRow(0))
			mock.ExpectQuery("SELECT role FROM users").WillReturnError(databaseFault)
		}},
		{"owned projects", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"member"}).AddRow(0))
			mock.ExpectQuery("SELECT role FROM users").WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow("user"))
			mock.ExpectQuery("SELECT COUNT").WillReturnError(databaseFault)
		}},
		{"clear organization assignments", func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"member"}).AddRow(0))
			mock.ExpectQuery("SELECT role FROM users").WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow("admin"))
			mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectBegin()
			test.prepare(mock)
			mock.ExpectRollback()
			tx, err := store.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			expectError(t, store.finalizeOrganizationExit(ctx, tx, "o", "u"))
			_ = tx.Rollback()
		})
	}
}

func TestCreateProjectDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		admin   bool
		prepare func(sqlmock.Sqlmock)
	}{
		{"organization lookup", true, func(mock sqlmock.Sqlmock) { mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault) }},
		{"missing organization", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(0))
		}},
		{"membership lookup", false, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
			mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
		}},
		{"project insert", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
			mock.ExpectExec("INSERT INTO projects").WillReturnError(databaseFault)
		}},
		{"owner insert", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
			mock.ExpectExec("INSERT INTO projects").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("INSERT INTO project_members").WillReturnError(databaseFault)
		}},
		{"commit", true, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
			mock.ExpectExec("INSERT INTO projects").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("INSERT INTO project_members").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit().WillReturnError(databaseFault)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectBegin()
			test.prepare(mock)
			if test.name != "commit" {
				mock.ExpectRollback()
			}
			_, err := store.CreateProject(ctx, "u", "o", test.admin, "Name", "")
			expectError(t, err)
		})
	}
}

func TestProjectAccessDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("set team", func(t *testing.T) {
		tests := []struct {
			name    string
			prepare func(sqlmock.Sqlmock)
		}{
			{"missing project", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnError(sql.ErrNoRows)
			}},
			{"project lookup", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnError(databaseFault)
			}},
			{"team lookup", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
				mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnError(databaseFault)
			}},
			{"grant", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
				mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
				mock.ExpectExec("INSERT INTO project_team_access").WillReturnError(databaseFault)
			}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				store, mock := faultStore(t)
				mock.ExpectBegin()
				test.prepare(mock)
				mock.ExpectRollback()
				expectError(t, store.SetProjectTeam(ctx, "p", "t", core.ProjectViewer))
			})
		}
	})
	t.Run("remove team", func(t *testing.T) {
		for _, clear := range []bool{false, true} {
			store, mock := faultStore(t)
			mock.ExpectBegin()
			if !clear {
				mock.ExpectExec("DELETE FROM project_team_access").WillReturnError(databaseFault)
			} else {
				mock.ExpectExec("DELETE FROM project_team_access").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
			}
			mock.ExpectRollback()
			expectError(t, store.RemoveProjectTeam(ctx, "p", "t"))
		}
	})
	t.Run("set member", func(t *testing.T) {
		tests := []struct {
			name    string
			prepare func(sqlmock.Sqlmock)
		}{
			{"missing project", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnError(sql.ErrNoRows)
			}},
			{"project lookup", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnError(databaseFault)
			}},
			{"eligibility", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
				mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
			}},
			{"grant", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT organization_id FROM projects").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
				mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"eligible"}).AddRow(1))
				mock.ExpectExec("INSERT INTO project_members").WillReturnError(databaseFault)
			}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				store, mock := faultStore(t)
				mock.ExpectBegin()
				test.prepare(mock)
				mock.ExpectRollback()
				expectError(t, store.SetProjectMember(ctx, "p", "u", core.ProjectViewer))
			})
		}
	})
}

func workItemRows(title string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "project_id", "number", "title", "description", "status", "priority", "assignee_id", "creator_id", "created_at", "updated_at"}).
		AddRow("i", "p", 1, title, "", "backlog", "medium", nil, "u", 1000, 1000)
}

func TestWorkItemDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("create", func(t *testing.T) {
		tests := []struct {
			name    string
			prepare func(sqlmock.Sqlmock)
		}{
			{"assignee", func(mock sqlmock.Sqlmock) { mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault) }},
			{"insert", func(mock sqlmock.Sqlmock) { mock.ExpectExec("INSERT INTO work_items").WillReturnError(databaseFault) }},
			{"activity", func(mock sqlmock.Sqlmock) {
				mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO work_item_activity").WillReturnError(databaseFault)
			}},
			{"read", func(mock sqlmock.Sqlmock) {
				mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO work_item_activity").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
			}},
			{"commit", func(mock sqlmock.Sqlmock) {
				mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO work_item_activity").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Issue"))
				mock.ExpectCommit().WillReturnError(databaseFault)
			}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				store, mock := faultStore(t)
				mock.ExpectBegin()
				test.prepare(mock)
				if test.name != "commit" {
					mock.ExpectRollback()
				}
				assignee := ""
				if test.name == "assignee" {
					assignee = "u"
				}
				_, err := store.CreateWorkItem(ctx, "p", "u", "Issue", "", core.WorkItemBacklog, core.WorkItemMedium, assignee)
				expectError(t, err)
			})
		}
	})

	t.Run("update", func(t *testing.T) {
		tests := []struct {
			name    string
			prepare func(sqlmock.Sqlmock)
		}{
			{"read previous", func(mock sqlmock.Sqlmock) { mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault) }},
			{"assignee", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
			}},
			{"update", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectExec("UPDATE work_items SET title").WillReturnError(databaseFault)
			}},
			{"missing", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectExec("UPDATE work_items SET title").WillReturnResult(sqlmock.NewResult(0, 0))
			}},
			{"read current", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectExec("UPDATE work_items SET title").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
			}},
			{"activity", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectExec("UPDATE work_items SET title").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("New"))
				mock.ExpectExec("INSERT INTO work_item_activity").WillReturnError(databaseFault)
			}},
			{"commit", func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectExec("UPDATE work_items SET title").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery("SELECT id, project_id").WillReturnRows(workItemRows("Old"))
				mock.ExpectCommit().WillReturnError(databaseFault)
			}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				store, mock := faultStore(t)
				mock.ExpectBegin()
				test.prepare(mock)
				if test.name != "commit" {
					mock.ExpectRollback()
				}
				assignee := ""
				if test.name == "assignee" {
					assignee = "u"
				}
				_, err := store.UpdateWorkItem(ctx, "p", "i", "u", "New", "", core.WorkItemBacklog, core.WorkItemMedium, assignee)
				expectError(t, err)
			})
		}
	})
}

func TestRemoveProjectMemberAndDeviceDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	for _, clear := range []bool{false, true} {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		if !clear {
			mock.ExpectExec("DELETE FROM project_members").WillReturnError(databaseFault)
		} else {
			mock.ExpectExec("DELETE FROM project_members").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
		}
		mock.ExpectRollback()
		expectError(t, store.RemoveProjectMember(ctx, "p", "u"))
	}

	t.Run("device lookup", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT user_code").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.ConsumeDeviceAuthorization(ctx, "h")
		expectError(t, err)
	})
	t.Run("device consume", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT user_code").WillReturnRows(sqlmock.NewRows([]string{"user_code", "approved_by", "consumed_at", "expires_at"}).AddRow("CODE", "u", nil, 2000))
		mock.ExpectExec("UPDATE device_codes SET consumed_at").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.ConsumeDeviceAuthorization(ctx, "h")
		expectError(t, err)
	})
	t.Run("device commit", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT user_code").WillReturnRows(sqlmock.NewRows([]string{"user_code", "approved_by", "consumed_at", "expires_at"}).AddRow("CODE", nil, nil, 2000))
		mock.ExpectCommit().WillReturnError(databaseFault)
		_, err := store.ConsumeDeviceAuthorization(ctx, "h")
		expectError(t, err)
	})
}

func TestStoreHelperErrorPaths(t *testing.T) {
	ctx := context.Background()
	store, mock := faultStore(t)
	mock.ExpectQuery("SELECT id, project_id").WillReturnError(sql.ErrNoRows)
	if _, err := workItemByID(ctx, store.db, "p", "i"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("work item error=%v", err)
	}
	mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
	if _, err := projectAssignee(ctx, store.db, "p", "u"); err == nil {
		t.Fatal("assignee query error ignored")
	}
}
