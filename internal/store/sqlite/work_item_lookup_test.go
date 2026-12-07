package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

func TestWorkItemByNumber(t *testing.T) {
	ctx := context.Background()
	t.Run("found", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WithArgs("p", int64(1)).WillReturnRows(detailedRow())
		mock.ExpectQuery("SELECT links.work_item_id").WithArgs("i").WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "id", "project_id", "name", "color", "created_at"}))
		item, err := store.WorkItemByNumber(ctx, "p", 1)
		if err != nil || item.ID != "i" {
			t.Fatalf("item=%+v err=%v", item, err)
		}
	})
	t.Run("missing", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(sqlmock.NewRows(detailedColumns))
		_, err := store.WorkItemByNumber(ctx, "p", 2)
		if !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("query fault", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnError(databaseFault)
		_, err := store.WorkItemByNumber(ctx, "p", 1)
		expectError(t, err)
	})
	t.Run("scan fault", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(oneColumn())
		_, err := store.WorkItemByNumber(ctx, "p", 1)
		expectError(t, err)
	})
	t.Run("labels fault", func(t *testing.T) {
		store, mock := faultStore(t)
		mock.ExpectQuery("SELECT id, project_id").WillReturnRows(detailedRow())
		mock.ExpectQuery("SELECT links.work_item_id").WillReturnError(databaseFault)
		_, err := store.WorkItemByNumber(ctx, "p", 1)
		expectError(t, err)
	})
}
