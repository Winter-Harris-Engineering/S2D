package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMilestoneScannerWithDueDate(t *testing.T) {
	store, mock := faultStore(t)
	mock.ExpectQuery("SELECT id, project_id, title").WillReturnRows(sqlmock.NewRows([]string{"id", "project_id", "title", "description", "due_at", "closed", "created_at"}).AddRow("m", "p", "Milestone", "Description", 10, 1, 1))
	milestones, err := store.ListProjectMilestones(context.Background(), "p")
	if err != nil || len(milestones) != 1 || milestones[0].DueAt == nil {
		t.Fatalf("milestones = %+v, err = %v", milestones, err)
	}
}

func TestAdoptCurrentLegacySchema(t *testing.T) {
	database, mock := migrationDB(t)
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM schema_migrations").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT EXISTS.*sqlite_master").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
	for range migrations[:6] {
		mock.ExpectExec("INSERT INTO schema_migrations").WillReturnResult(sqlmock.NewResult(1, 1))
	}
	if err := adoptLegacySchema(context.Background(), database, func() time.Time { return time.Unix(1, 0) }); err != nil {
		t.Fatal(err)
	}
}
