package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func migrationDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = database.Close()
	})
	return database, mock
}

func expectMigrationLedger(mock sqlmock.Sqlmock) {
	mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT MAX\\(version\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(nil))
}

func expectRecordedLedger(mock sqlmock.Sqlmock) {
	expectMigrationLedger(mock)
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
}

func TestMigrationFaults(t *testing.T) {
	ctx := context.Background()
	now := func() time.Time { return time.Unix(1000, 0) }
	t.Run("ledger", func(t *testing.T) {
		database, mock := migrationDB(t)
		mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("inspect version", func(t *testing.T) {
		database, mock := migrationDB(t)
		mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT MAX\\(version\\) FROM schema_migrations").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("future version", func(t *testing.T) {
		database, mock := migrationDB(t)
		mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT MAX\\(version\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(999))
		if err := applyMigrations(ctx, database, now); err == nil || !strings.Contains(err.Error(), "database schema version 999 is newer than this server supports") {
			t.Fatalf("future schema error = %v", err)
		}
	})
	t.Run("inspect ledger", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectMigrationLedger(mock)
		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM schema_migrations").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("inspect legacy", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectMigrationLedger(mock)
		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery("SELECT EXISTS.*sqlite_master").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("adopt", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectMigrationLedger(mock)
		mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		mock.ExpectQuery("SELECT EXISTS.*sqlite_master").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		mock.ExpectExec("INSERT INTO schema_migrations").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("inspect migration", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("begin", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(0))
		mock.ExpectBegin().WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("script", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("PRAGMA foreign_keys").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("record", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("PRAGMA foreign_keys").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO schema_migrations").WillReturnError(databaseFault)
		mock.ExpectRollback()
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("commit", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(0))
		mock.ExpectBegin()
		mock.ExpectExec("PRAGMA foreign_keys").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO schema_migrations").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit().WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("validation query", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		for range migrations {
			mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		}
		mock.ExpectQuery("SELECT id, email").WillReturnError(databaseFault)
		expectError(t, applyMigrations(ctx, database, now))
	})
	t.Run("validation close", func(t *testing.T) {
		database, mock := migrationDB(t)
		expectRecordedLedger(mock)
		for range migrations {
			mock.ExpectQuery("SELECT EXISTS.*schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		}
		mock.ExpectQuery("SELECT id, email").WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}).AddRow("u", "e", "n", "user", 0, 1).CloseError(databaseFault))
		expectError(t, applyMigrations(ctx, database, now))
	})
}
