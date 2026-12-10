package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

var detailedColumns = []string{"id", "project_id", "number", "title", "description", "status", "priority", "assignee_id", "creator_id", "created_at", "updated_at", "acceptance_notes", "due_at", "milestone_id", "version", "milestone_title", "milestone_closed", "assignee_name", "assignee_email"}

func detailedRow() *sqlmock.Rows {
	return sqlmock.NewRows(detailedColumns).AddRow("i", "p", 1, "Title", "Description", "ready", "high", nil, "u", 1, 2, "Accept", nil, nil, 1, nil, nil, nil, nil)
}

// fullPatch sets every field, as a client that sends the whole issue does.
func fullPatch(changes core.WorkItemChanges) core.WorkItemPatch {
	labels := append([]string{}, changes.LabelIDs...)
	return core.WorkItemPatch{Title: &changes.Title, Description: &changes.Description, AcceptanceNotes: &changes.AcceptanceNotes,
		Status: &changes.Status, Priority: &changes.Priority, AssigneeID: &changes.AssigneeID, MilestoneID: &changes.MilestoneID,
		DueAt: changes.DueAt, ClearDueAt: changes.DueAt == nil, LabelIDs: &labels}
}

func TestCollaborationQueryFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("detailed query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
		_, err := store.ListWorkItemsDetailed(ctx, "p")
		expectError(t, err)
	})
	t.Run("detailed scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(oneColumn())
		_, err := store.ListWorkItemsDetailed(ctx, "p")
		expectError(t, err)
	})
	t.Run("detailed rows", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(detailedRow().RowError(0, databaseFault))
		_, err := store.ListWorkItemsDetailed(ctx, "p")
		expectError(t, err)
	})
	t.Run("detailed labels", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(detailedRow())
		mock.ExpectQuery("SELECT links.work_item_id").WillReturnError(databaseFault)
		_, err := store.ListWorkItemsDetailed(ctx, "p")
		expectError(t, err)
	})
	t.Run("label query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id, name, color").WillReturnError(databaseFault)
		_, err := store.ListProjectLabels(ctx, "p")
		expectError(t, err)
	})
	t.Run("label scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id, name, color").WillReturnRows(oneColumn())
		_, err := store.ListProjectLabels(ctx, "p")
		expectError(t, err)
	})
	t.Run("label rows", func(t *testing.T) {
		store, mock := faultStore(t)
		rows := sqlmock.NewRows([]string{"id", "project_id", "name", "color", "created_at"}).AddRow("l", "p", "Label", "#000000", 1).RowError(0, databaseFault)
		mock.ExpectQuery("SELECT id, project_id, name, color").WillReturnRows(rows)
		_, err := store.ListProjectLabels(ctx, "p")
		expectError(t, err)
	})
	t.Run("milestone query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id, title").WillReturnError(databaseFault)
		_, err := store.ListProjectMilestones(ctx, "p")
		expectError(t, err)
	})
	t.Run("milestone scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id, title").WillReturnRows(oneColumn())
		_, err := store.ListProjectMilestones(ctx, "p")
		expectError(t, err)
	})
	t.Run("milestone rows", func(t *testing.T) {
		store, mock := faultStore(t)
		rows := sqlmock.NewRows([]string{"id", "project_id", "title", "description", "due_at", "closed", "created_at"}).AddRow("m", "p", "M", "", nil, 0, 1).RowError(0, databaseFault)
		mock.ExpectQuery("SELECT id, project_id, title").WillReturnRows(rows)
		_, err := store.ListProjectMilestones(ctx, "p")
		expectError(t, err)
	})
	t.Run("comments existence", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnError(databaseFault)
		_, err := store.ListWorkItemComments(ctx, "p", "i")
		expectError(t, err)
	})
	t.Run("comments query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnRows(sqlmock.NewRows([]string{"number"}).AddRow(1))
		mock.ExpectQuery("SELECT comments.id").WillReturnError(databaseFault)
		_, err := store.ListWorkItemComments(ctx, "p", "i")
		expectError(t, err)
	})
	t.Run("comments scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnRows(sqlmock.NewRows([]string{"number"}).AddRow(1))
		mock.ExpectQuery("SELECT comments.id").WillReturnRows(oneColumn())
		_, err := store.ListWorkItemComments(ctx, "p", "i")
		expectError(t, err)
	})
	t.Run("comments rows", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnRows(sqlmock.NewRows([]string{"number"}).AddRow(1))
		rows := sqlmock.NewRows([]string{"id", "work_item_id", "body", "created_at", "user_id", "email", "display", "role", "disabled", "user_created"}).AddRow("c", "i", "B", 1, "u", "e", "N", "user", 0, 1).RowError(0, databaseFault)
		mock.ExpectQuery("SELECT comments.id").WillReturnRows(rows)
		_, err := store.ListWorkItemComments(ctx, "p", "i")
		expectError(t, err)
	})
	t.Run("audit query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT events.id").WillReturnError(databaseFault)
		_, err := store.ListAudit(ctx)
		expectError(t, err)
	})
	t.Run("audit scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT events.id").WillReturnRows(oneColumn())
		_, err := store.ListAudit(ctx)
		expectError(t, err)
	})
	t.Run("audit rows", func(t *testing.T) {
		store, mock := faultStore(t)
		rows := sqlmock.NewRows([]string{"id", "action", "target_type", "target_id", "target_name", "detail", "created", "actor_id", "email", "display", "role", "disabled", "actor_created"}).AddRow("e", "a", "t", "i", "n", "d", 1, nil, nil, nil, nil, nil, nil).RowError(0, databaseFault)
		mock.ExpectQuery("SELECT events.id").WillReturnRows(rows)
		_, err := store.ListAudit(ctx)
		expectError(t, err)
	})
}

func TestCollaborationHelperFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("empty labels", func(t *testing.T) {
		if err := loadWorkItemLabels(ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("label scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT links.work_item_id").WillReturnRows(oneColumn())
		expectError(t, loadWorkItemLabels(ctx, store.db, []core.WorkItem{{ID: "i"}}))
	})
	t.Run("label rows", func(t *testing.T) {
		store, mock := faultStore(t)
		rows := sqlmock.NewRows([]string{"work_item_id", "id", "project_id", "name", "color", "created_at"}).AddRow("i", "l", "p", "L", "#000000", 1).RowError(0, databaseFault)
		mock.ExpectQuery("SELECT links.work_item_id").WillReturnRows(rows)
		expectError(t, loadWorkItemLabels(ctx, store.db, []core.WorkItem{{ID: "i"}}))
	})
	t.Run("milestone reference", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT EXISTS.*project_milestones").WillReturnError(databaseFault)
		_, _, err := validatePlanningReferences(ctx, store.db, "p", "m", nil)
		expectError(t, err)
	})
	t.Run("label reference", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT EXISTS.*project_labels").WillReturnError(databaseFault)
		_, _, err := validatePlanningReferences(ctx, store.db, "p", "", []string{"l"})
		expectError(t, err)
	})
	t.Run("detailed generic scan", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(oneColumn())
		_, err := detailedWorkItemByID(ctx, store.db, "p", "i")
		expectError(t, err)
	})
	t.Run("detailed label query", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(detailedRow())
		mock.ExpectQuery("SELECT links.work_item_id").WillReturnError(databaseFault)
		_, err := detailedWorkItemByID(ctx, store.db, "p", "i")
		expectError(t, err)
	})
	if sameTime(nil, &time.Time{}) || !sameTime(nil, nil) {
		t.Fatal("unexpected nil time comparison")
	}
	now := time.Now()
	copy := now
	if !sameTime(&now, &copy) {
		t.Fatal("equal times differ")
	}
	if !errors.Is(deleteScoped(nil, databaseFault), databaseFault) {
		t.Fatal("deleteScoped did not preserve error")
	}
	if !errors.Is(deleteScoped(sqlmock.NewErrorResult(databaseFault), nil), core.ErrNotFound) {
		t.Fatal("rows-affected failure should be not found")
	}
}

func TestCollaborationMutationFaults(t *testing.T) {
	ctx := context.Background()
	t.Run("delete label", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("DELETE FROM project_labels").WillReturnError(databaseFault)
		expectError(t, store.DeleteProjectLabel(ctx, "p", "l"))
	})
	t.Run("delete milestone", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("DELETE FROM project_milestones").WillReturnError(databaseFault)
		expectError(t, store.DeleteProjectMilestone(ctx, "p", "m"))
	})
	t.Run("update milestone", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("UPDATE project_milestones").WillReturnError(databaseFault)
		_, err := store.UpdateProjectMilestone(ctx, "p", "m", "M", "", nil, false)
		expectError(t, err)
	})
	t.Run("reload milestone", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("UPDATE project_milestones").WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT id, project_id, title").WillReturnError(databaseFault)
		_, err := store.UpdateProjectMilestone(ctx, "p", "m", "M", "", nil, false)
		expectError(t, err)
	})
	t.Run("create comment existence", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnError(databaseFault)
		_, err := store.CreateWorkItemComment(ctx, "p", "i", "u", "body")
		expectError(t, err)
	})
	t.Run("create comment insert", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnRows(sqlmock.NewRows([]string{"number"}).AddRow(1))
		mock.ExpectExec("INSERT INTO work_item_comments").WillReturnError(databaseFault)
		_, err := store.CreateWorkItemComment(ctx, "p", "i", "u", "body")
		expectError(t, err)
	})
	t.Run("create comment author", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT number FROM work_items").WillReturnRows(sqlmock.NewRows([]string{"number"}).AddRow(1))
		mock.ExpectExec("INSERT INTO work_item_comments").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectQuery("SELECT id, email, display_name").WillReturnError(databaseFault)
		_, err := store.CreateWorkItemComment(ctx, "p", "i", "u", "body")
		expectError(t, err)
	})
	t.Run("audit insert", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectExec("INSERT INTO audit_events").WillReturnError(databaseFault)
		expectError(t, store.RecordAudit(ctx, "u", "a", "t", "i", "n", "d"))
	})
}
