package sqlite

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

func detailedRowWithTitle(title string) *sqlmock.Rows {
	return sqlmock.NewRows(detailedColumns).AddRow("i", "p", 1, title, "Description", "ready", "high", nil, "u", 1, 2, "Accept", nil, nil, 1, nil, nil, nil, nil)
}

func expectDetailedLookup(mock sqlmock.Sqlmock, title string) {
	mock.ExpectQuery("SELECT id, project_id").WillReturnRows(detailedRowWithTitle(title))
	mock.ExpectQuery("SELECT links.work_item_id").WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "id", "project_id", "name", "color", "created_at"}))
}

func TestCreateDetailedWorkItemFaults(t *testing.T) {
	ctx := context.Background()
	base := core.WorkItemChanges{Title: "Title", Status: core.WorkItemReady, Priority: core.WorkItemHigh}
	t.Run("begin", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin().WillReturnError(databaseFault)
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
	t.Run("assignee", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT EXISTS.*project_user_access").WillReturnError(databaseFault)
		mock.ExpectRollback()
		changes := base
		changes.AssigneeID = "u"
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", changes)
		expectError(t, err)
	})
	t.Run("insert", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO work_items").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
	t.Run("replace delete", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
	t.Run("replace insert", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT EXISTS.*project_labels").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
		mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO work_item_labels").WillReturnError(databaseFault)
		mock.ExpectRollback()
		changes := base
		changes.LabelIDs = []string{"l"}
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", changes)
		expectError(t, err)
	})
	t.Run("activity", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO work_item_activity").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
	t.Run("reload", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO work_item_activity").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
	t.Run("commit", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO work_items").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec("INSERT INTO work_item_activity").WillReturnResult(sqlmock.NewResult(1, 1))
		expectDetailedLookup(mock, "Title")
		mock.ExpectCommit().WillReturnError(databaseFault)
		_, err := store.CreateWorkItemDetailed(ctx, "p", "u", base)
		expectError(t, err)
	})
}

func TestUpdateDetailedWorkItemFaults(t *testing.T) {
	ctx := context.Background()
	base := core.WorkItemChanges{Title: "Changed", Status: core.WorkItemReady, Priority: core.WorkItemHigh}
	t.Run("begin", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin().WillReturnError(databaseFault)
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("previous", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("assignee", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectQuery("SELECT EXISTS.*project_user_access").WillReturnError(databaseFault)
		mock.ExpectRollback()
		changes := base
		changes.AssigneeID = "u"
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(changes))
		expectError(t, err)
	})
	t.Run("planning", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectQuery("SELECT EXISTS.*project_milestones").WillReturnError(databaseFault)
		mock.ExpectRollback()
		changes := base
		changes.MilestoneID = "m"
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(changes))
		expectError(t, err)
	})
	t.Run("update", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("missing", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("replace", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("reload", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("activity", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		expectDetailedLookup(mock, "Changed")
		mock.ExpectExec("INSERT INTO work_item_activity").WillReturnError(databaseFault)
		mock.ExpectRollback()
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
	t.Run("commit", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectBegin()
		expectDetailedLookup(mock, "Title")
		mock.ExpectExec("UPDATE work_items").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("DELETE FROM work_item_labels").WillReturnResult(sqlmock.NewResult(0, 0))
		expectDetailedLookup(mock, "Changed")
		mock.ExpectExec("INSERT INTO work_item_activity").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectCommit().WillReturnError(databaseFault)
		_, err := store.UpdateWorkItemDetailed(ctx, "p", "i", "u", fullPatch(base))
		expectError(t, err)
	})
}
