package sqlite

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func preserveOperationFunctions(t *testing.T) {
	t.Helper()
	abs, stat, mkdir, chmod := operationAbs, operationStat, operationMkdirAll, operationChmod
	openInput, openOutput, copyValue, closeValue := restoreOpenInput, restoreOpenOutput, restoreCopy, restoreClose
	removeValue, openDatabase := restoreRemove, restoreOpenDatabase
	t.Cleanup(func() {
		operationAbs, operationStat, operationMkdirAll, operationChmod = abs, stat, mkdir, chmod
		restoreOpenInput, restoreOpenOutput, restoreCopy, restoreClose = openInput, openOutput, copyValue, closeValue
		restoreRemove, restoreOpenDatabase = removeValue, openDatabase
	})
}

func TestBackupFilesystemFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("absolute path", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationAbs = func(string) (string, error) { return "", databaseFault }
		expectError(t, testStore(t).Backup(ctx, "backup.db"))
	})
	t.Run("stat", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationStat = func(string) (fs.FileInfo, error) { return nil, databaseFault }
		expectError(t, testStore(t).Backup(ctx, "backup.db"))
	})
	t.Run("mkdir", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationStat = func(string) (fs.FileInfo, error) { return nil, os.ErrNotExist }
		operationMkdirAll = func(string, fs.FileMode) error { return databaseFault }
		expectError(t, testStore(t).Backup(ctx, "backup.db"))
	})
	t.Run("vacuum", func(t *testing.T) {
		preserveOperationFunctions(t)
		store, mock := faultStore(t)
		mock.ExpectExec("VACUUM INTO").WillReturnError(databaseFault)
		expectError(t, store.Backup(ctx, filepath.Join(t.TempDir(), "backup.db")))
	})
	t.Run("chmod", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationChmod = func(string, fs.FileMode) error { return databaseFault }
		expectError(t, testStore(t).Backup(ctx, filepath.Join(t.TempDir(), "backup.db")))
	})
}

func TestRestoreFilesystemFaults(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.db")
	if err := os.WriteFile(source, []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("stat", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationStat = func(string) (fs.FileInfo, error) { return nil, databaseFault }
		expectError(t, Restore(source, filepath.Join(t.TempDir(), "restored.db")))
	})
	t.Run("mkdir", func(t *testing.T) {
		preserveOperationFunctions(t)
		operationMkdirAll = func(string, fs.FileMode) error { return databaseFault }
		expectError(t, Restore(source, filepath.Join(t.TempDir(), "nested", "restored.db")))
	})
	t.Run("open output", func(t *testing.T) {
		preserveOperationFunctions(t)
		restoreOpenOutput = func(string, int, fs.FileMode) (*os.File, error) { return nil, databaseFault }
		expectError(t, Restore(source, filepath.Join(t.TempDir(), "restored.db")))
	})
	t.Run("copy", func(t *testing.T) {
		preserveOperationFunctions(t)
		restoreCopy = func(io.Writer, io.Reader) (int64, error) { return 0, databaseFault }
		destination := filepath.Join(t.TempDir(), "restored.db")
		expectError(t, Restore(source, destination))
		if _, err := os.Stat(destination); !os.IsNotExist(err) {
			t.Fatalf("copy failure destination survived: %v", err)
		}
	})
	t.Run("close", func(t *testing.T) {
		preserveOperationFunctions(t)
		restoreClose = func(*os.File) error { return databaseFault }
		destination := filepath.Join(t.TempDir(), "restored.db")
		expectError(t, Restore(source, destination))
		if _, err := os.Stat(destination); !os.IsNotExist(err) {
			t.Fatalf("close failure destination survived: %v", err)
		}
	})
	t.Run("verification", func(t *testing.T) {
		preserveOperationFunctions(t)
		database, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("bad"))
		mock.ExpectClose()
		restoreOpenDatabase = func(string) (*Store, error) { return &Store{db: database}, nil }
		destination := filepath.Join(t.TempDir(), "restored.db")
		expectError(t, Restore(source, destination))
		if _, err := os.Stat(destination); !os.IsNotExist(err) {
			t.Fatalf("verification failure destination survived: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("database close", func(t *testing.T) {
		preserveOperationFunctions(t)
		database, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectQuery("PRAGMA integrity_check").WillReturnRows(sqlmock.NewRows([]string{"integrity_check"}).AddRow("ok"))
		mock.ExpectQuery("PRAGMA foreign_key_check").WillReturnRows(sqlmock.NewRows([]string{"table", "rowid", "parent", "fkid"}))
		mock.ExpectClose().WillReturnError(databaseFault)
		restoreOpenDatabase = func(string) (*Store, error) { return &Store{db: database}, nil }
		expectError(t, Restore(source, filepath.Join(t.TempDir(), "restored.db")))
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}
