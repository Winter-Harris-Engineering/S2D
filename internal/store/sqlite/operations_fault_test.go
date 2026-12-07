package sqlite

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestResetUserPasswordFaults(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		prepare func(sqlmock.Sqlmock)
	}{
		{"begin", func(mock sqlmock.Sqlmock) { mock.ExpectBegin().WillReturnError(databaseFault) }},
		{"update", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE users SET password_hash").WillReturnError(databaseFault)
			mock.ExpectRollback()
		}},
		{"sessions", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE users SET password_hash").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("DELETE FROM sessions").WillReturnError(databaseFault)
			mock.ExpectRollback()
		}},
		{"commit", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE users SET password_hash").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("DELETE FROM sessions").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit().WillReturnError(databaseFault)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			test.prepare(mock)
			expectError(t, store.ResetUserPassword(ctx, "u", "hash"))
		})
	}
}

func TestDeleteOrganizationFaults(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		prepare func(sqlmock.Sqlmock)
	}{
		{"begin", func(mock sqlmock.Sqlmock) { mock.ExpectBegin().WillReturnError(databaseFault) }},
		{"dependents", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT.*COUNT").WillReturnError(databaseFault)
			mock.ExpectRollback()
		}},
		{"delete", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT.*COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("DELETE FROM organizations").WillReturnError(databaseFault)
			mock.ExpectRollback()
		}},
		{"commit", func(mock sqlmock.Sqlmock) {
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT.*COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("DELETE FROM organizations").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit().WillReturnError(databaseFault)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			test.prepare(mock)
			expectError(t, store.DeleteOrganization(ctx, "o"))
		})
	}
}

func expectTeamLookup(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow("o"))
}

func expectTeamMembers(mock sqlmock.Sqlmock, rows *sqlmock.Rows) {
	mock.ExpectQuery("SELECT user_id FROM team_members").WillReturnRows(rows)
}

func expectTeamProjects(mock sqlmock.Sqlmock, rows *sqlmock.Rows) {
	mock.ExpectQuery("SELECT project_id FROM project_team_access").WillReturnRows(rows)
}

func TestDeleteTeamFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("begin", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin().WillReturnError(databaseFault)
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("lookup", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT organization_id FROM teams").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("member query", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		mock.ExpectQuery("SELECT user_id FROM team_members").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("member scan", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id", "extra"}).AddRow("u", "x"))
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("member rows", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}).AddRow("u").RowError(0, databaseFault))
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("project query", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		mock.ExpectQuery("SELECT project_id FROM project_team_access").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("project scan", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id", "extra"}).AddRow("p", "x"))
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("project rows", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id"}).AddRow("p").RowError(0, databaseFault))
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("delete", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id"}))
		mock.ExpectExec("DELETE FROM teams").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("assignments", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id"}).AddRow("p"))
		mock.ExpectExec("DELETE FROM teams").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("UPDATE work_items SET assignee_id").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("membership cleanup", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}).AddRow("u"))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id"}))
		mock.ExpectExec("DELETE FROM teams").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
	t.Run("commit", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTeamLookup(mock)
		expectTeamMembers(mock, sqlmock.NewRows([]string{"user_id"}))
		expectTeamProjects(mock, sqlmock.NewRows([]string{"project_id"}))
		mock.ExpectExec("DELETE FROM teams").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit().WillReturnError(databaseFault)
		expectError(t, store.DeleteTeam(ctx, "t"))
	})
}

func expectTransferLookup(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT organization_id, owner_id FROM projects").WillReturnRows(sqlmock.NewRows([]string{"organization_id", "owner_id"}).AddRow("o", "old"))
}

func expectEligibleOwner(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"eligible"}).AddRow(1))
}

func TestTransferProjectOwnerFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("begin", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin().WillReturnError(databaseFault)
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("lookup", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT organization_id, owner_id FROM projects").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("eligibility", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTransferLookup(mock)
		mock.ExpectQuery("SELECT EXISTS").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("old owner", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTransferLookup(mock)
		expectEligibleOwner(mock)
		mock.ExpectExec("UPDATE project_members").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("new owner", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTransferLookup(mock)
		expectEligibleOwner(mock)
		mock.ExpectExec("UPDATE project_members").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("INSERT INTO project_members").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("project", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTransferLookup(mock)
		expectEligibleOwner(mock)
		mock.ExpectExec("UPDATE project_members").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("INSERT INTO project_members").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("UPDATE projects SET owner_id").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
	t.Run("commit", func(t *testing.T) {
		store, mock := faultStore(t)
		expectTransferLookup(mock)
		expectEligibleOwner(mock)
		mock.ExpectExec("UPDATE project_members").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("INSERT INTO project_members").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("UPDATE projects SET owner_id").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit().WillReturnError(databaseFault)
		expectError(t, store.TransferProjectOwner(ctx, "p", "new"))
	})
}
