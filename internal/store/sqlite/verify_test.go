package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestVerify(t *testing.T) {
	ctx := context.Background()
	newStore := func(t *testing.T) (*Store, sqlmock.Sqlmock) {
		t.Helper()
		database, mock := migrationDB(t)
		return &Store{db: database}, mock
	}
	t.Run("valid", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("ok"))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(sqlmock.NewRows([]string{"table", "rowid", "parent", "fkid"}))
		if err := store.Verify(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("integrity query", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnError(databaseFault)
		expectError(t, store.Verify(ctx))
	})
	t.Run("integrity result", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("malformed"))
		expectError(t, store.Verify(ctx))
	})
	t.Run("foreign key query", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("ok"))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnError(databaseFault)
		expectError(t, store.Verify(ctx))
	})
	t.Run("foreign key violation", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("ok"))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(sqlmock.NewRows([]string{"table", "rowid", "parent", "fkid"}).AddRow("projects", 1, "users", 0))
		expectError(t, store.Verify(ctx))
	})
	t.Run("foreign key row error", func(t *testing.T) {
		store, mock := newStore(t)
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("ok"))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(sqlmock.NewRows([]string{"table", "rowid", "parent", "fkid"}).AddRow("projects", 1, "users", 0).RowError(0, databaseFault))
		expectError(t, store.Verify(ctx))
	})
}

func TestOpenRejectsFutureSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (999, 'future', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if newer, err := Open(path); err == nil {
		_ = newer.Close()
		t.Fatal("older binary accepted future schema")
	} else if !strings.Contains(err.Error(), "newer than this server supports") {
		t.Fatal(err)
	}
}
