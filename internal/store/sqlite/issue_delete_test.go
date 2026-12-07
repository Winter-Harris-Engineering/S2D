package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

func TestDeleteWorkItemCascadesAndPreservesIssueNumbers(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	admin, err := store.BootstrapAdmin(ctx, "Administrator", "admin@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	organization, err := store.CreateOrganization(ctx, "Engineering")
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.CreateProject(ctx, admin.ID, organization.ID, true, "Planner", "")
	if err != nil {
		t.Fatal(err)
	}
	label, err := store.CreateProjectLabel(ctx, project.ID, "Obsolete", "#112233")
	if err != nil {
		t.Fatal(err)
	}
	changes := core.WorkItemChanges{Title: "Delete me", Status: core.WorkItemBacklog, Priority: core.WorkItemMedium, LabelIDs: []string{label.ID}}
	item, err := store.CreateWorkItemDetailed(ctx, project.ID, admin.ID, changes)
	if err != nil || item.Number != 1 {
		t.Fatalf("item=%+v err=%v", item, err)
	}
	if _, err := store.CreateWorkItemComment(ctx, project.ID, item.ID, admin.ID, "Discussion"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteWorkItem(ctx, "other-project", item.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("cross-project delete=%v", err)
	}
	if err := store.DeleteWorkItem(ctx, project.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"work_items", "work_item_activity", "work_item_comments", "work_item_labels"} {
		var count int
		if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE "+map[string]string{"work_items": "id", "work_item_activity": "work_item_id", "work_item_comments": "work_item_id", "work_item_labels": "work_item_id"}[table]+" = ?", item.ID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s count=%d err=%v", table, count, err)
		}
	}
	if err := store.DeleteWorkItem(ctx, project.ID, item.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("repeated delete=%v", err)
	}
	changes.Title = "Next issue"
	next, err := store.CreateWorkItemDetailed(ctx, project.ID, admin.ID, changes)
	if err != nil || next.Number != 2 {
		t.Fatalf("next detailed item=%+v err=%v", next, err)
	}
	legacy, err := store.CreateWorkItem(ctx, project.ID, admin.ID, "Third issue", "", core.WorkItemBacklog, core.WorkItemMedium, "")
	if err != nil || legacy.Number != 3 {
		t.Fatalf("legacy item=%+v err=%v", legacy, err)
	}
}

func TestDeleteWorkItemDatabaseFault(t *testing.T) {
	store, mock := faultStore(t)
	mock.ExpectExec("DELETE FROM work_items").WithArgs("i", "p").WillReturnError(databaseFault)
	if err := store.DeleteWorkItem(context.Background(), "p", "i"); err == nil {
		t.Fatal("database fault was ignored")
	}
	mock.ExpectExec("DELETE FROM work_items").WithArgs("i", "p").WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.DeleteWorkItem(context.Background(), "p", "i"); err != nil {
		t.Fatal(err)
	}
}
