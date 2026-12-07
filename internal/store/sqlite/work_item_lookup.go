package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"s2d/internal/core"
)

// WorkItemByNumber resolves a human-facing issue number within a project.
func (s *Store) WorkItemByNumber(ctx context.Context, projectID string, number int64) (core.WorkItem, error) {
	item, err := scanDetailedWorkItem(s.db.QueryRowContext(ctx, detailedWorkItemSelect+` WHERE project_id = ? AND number = ?`, projectID, number))
	if errors.Is(err, sql.ErrNoRows) {
		return core.WorkItem{}, core.ErrNotFound
	}
	if err != nil {
		return core.WorkItem{}, err
	}
	items := []core.WorkItem{item}
	if err := loadWorkItemLabels(ctx, s.db, items); err != nil {
		return core.WorkItem{}, err
	}
	return items[0], nil
}
