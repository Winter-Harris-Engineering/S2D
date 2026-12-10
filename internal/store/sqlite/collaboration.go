package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"s2d/internal/core"
)

type planningQueryer interface {
	queryRower
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *Store) ListWorkItemsDetailed(ctx context.Context, projectID string) ([]core.WorkItem, error) {
	rows, err := s.db.QueryContext(ctx, detailedWorkItemSelect+` WHERE project_id = ? ORDER BY number DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []core.WorkItem
	for rows.Next() {
		item, err := scanDetailedWorkItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := loadWorkItemLabels(ctx, s.db, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) CreateWorkItemDetailed(ctx context.Context, projectID, creatorID string, changes core.WorkItemChanges) (core.WorkItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkItem{}, err
	}
	defer tx.Rollback()
	assignee, err := projectAssignee(ctx, tx, projectID, changes.AssigneeID)
	if err != nil {
		return core.WorkItem{}, err
	}
	milestone, labels, err := validatePlanningReferences(ctx, tx, projectID, changes.MilestoneID, changes.LabelIDs)
	if err != nil {
		return core.WorkItem{}, err
	}
	now := s.now().UTC()
	id := uuid.NewString()
	_, err = tx.ExecContext(ctx, `INSERT INTO work_items
		(id, project_id, number, title, description, status, priority, assignee_id, creator_id, created_at, updated_at, acceptance_notes, due_at, milestone_id)
		SELECT ?, ?, next_issue_number, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		FROM projects WHERE id = ?`, id, projectID, strings.TrimSpace(changes.Title), strings.TrimSpace(changes.Description), changes.Status,
		changes.Priority, assignee, creatorID, now.Unix(), now.Unix(), strings.TrimSpace(changes.AcceptanceNotes), unixOrNil(changes.DueAt), milestone, projectID)
	if err != nil {
		return core.WorkItem{}, classify(err)
	}
	if err := replaceWorkItemLabels(ctx, tx, id, labels); err != nil {
		return core.WorkItem{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_activity (id, work_item_id, actor_id, action, detail, created_at)
		VALUES (?, ?, ?, 'created', 'Created the issue', ?)`, "created-"+strings.ReplaceAll(id, "-", ""), id, creatorID, now.Unix()); err != nil {
		return core.WorkItem{}, err
	}
	item, err := detailedWorkItemByID(ctx, tx, projectID, id)
	if err != nil {
		return core.WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return core.WorkItem{}, err
	}
	return item, nil
}

// UpdateWorkItemDetailed applies a patch and records what changed. A patch that
// changes nothing leaves the issue, its version, and its activity alone. With
// IfVersion, a stale version returns the current issue and ErrVersionConflict.
func (s *Store) UpdateWorkItemDetailed(ctx context.Context, projectID, itemID, actorID string, patch core.WorkItemPatch) (core.WorkItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkItem{}, err
	}
	defer tx.Rollback()
	previous, err := detailedWorkItemByID(ctx, tx, projectID, itemID)
	if err != nil {
		return core.WorkItem{}, err
	}
	if patch.IfVersion > 0 && patch.IfVersion != previous.Version {
		return previous, core.ErrVersionConflict
	}
	changes := patch.Apply(previous)
	// Validate only the references this request sets.
	assignee := nullable(previous.AssigneeID)
	if patch.AssigneeID != nil {
		if assignee, err = projectAssignee(ctx, tx, projectID, changes.AssigneeID); err != nil {
			return core.WorkItem{}, err
		}
	}
	milestone, labels := nullable(previous.MilestoneID), changes.LabelIDs
	if patch.MilestoneID != nil || patch.LabelIDs != nil {
		if milestone, labels, err = validatePlanningReferences(ctx, tx, projectID, changes.MilestoneID, changes.LabelIDs); err != nil {
			return core.WorkItem{}, err
		}
	}
	now := s.now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE work_items SET title = ?, description = ?, status = ?, priority = ?, assignee_id = ?,
		acceptance_notes = ?, due_at = ?, milestone_id = ?, updated_at = ?, version = version + 1 WHERE id = ? AND project_id = ?`,
		strings.TrimSpace(changes.Title), strings.TrimSpace(changes.Description), changes.Status, changes.Priority, assignee,
		strings.TrimSpace(changes.AcceptanceNotes), unixOrNil(changes.DueAt), milestone, now.Unix(), itemID, projectID)
	if err != nil {
		return core.WorkItem{}, classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.WorkItem{}, core.ErrNotFound
	}
	if patch.LabelIDs != nil {
		if err := replaceWorkItemLabels(ctx, tx, itemID, labels); err != nil {
			return core.WorkItem{}, err
		}
	}
	item, err := detailedWorkItemByID(ctx, tx, projectID, itemID)
	if err != nil {
		return core.WorkItem{}, err
	}
	detail := describeDetailedWorkItemChange(previous, item)
	if detail == "" {
		// Nothing changed: the deferred rollback discards the write.
		return previous, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_activity (id, work_item_id, actor_id, action, detail, created_at)
		VALUES (?, ?, ?, 'updated', ?, ?)`, uuid.NewString(), itemID, actorID, detail, now.Unix()); err != nil {
		return core.WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return core.WorkItem{}, err
	}
	return item, nil
}

// The subqueries name the milestone and assignee without joins, so callers can
// filter on unqualified work_items columns.
const detailedWorkItemSelect = `SELECT id, project_id, number, title, description, status, priority,
	assignee_id, creator_id, created_at, updated_at, acceptance_notes, due_at, milestone_id, version,
	(SELECT title FROM project_milestones WHERE id = work_items.milestone_id),
	(SELECT closed FROM project_milestones WHERE id = work_items.milestone_id),
	(SELECT display_name FROM users WHERE id = work_items.assignee_id),
	(SELECT email FROM users WHERE id = work_items.assignee_id) FROM work_items`

func scanDetailedWorkItem(row scanner) (core.WorkItem, error) {
	var item core.WorkItem
	var assignee, creator, milestone, milestoneTitle, assigneeName, assigneeEmail sql.NullString
	var created, updated int64
	var due, milestoneClosed sql.NullInt64
	err := row.Scan(&item.ID, &item.ProjectID, &item.Number, &item.Title, &item.Description, &item.Status, &item.Priority,
		&assignee, &creator, &created, &updated, &item.AcceptanceNotes, &due, &milestone, &item.Version,
		&milestoneTitle, &milestoneClosed, &assigneeName, &assigneeEmail)
	item.AssigneeID = assignee.String
	item.CreatorID = creator.String
	item.MilestoneID = milestone.String
	item.CreatedAt = time.Unix(created, 0).UTC()
	item.UpdatedAt = time.Unix(updated, 0).UTC()
	item.Labels = []core.ProjectLabel{}
	if due.Valid {
		value := time.Unix(due.Int64, 0).UTC()
		item.DueAt = &value
	}
	if item.MilestoneID != "" {
		item.Milestone = &core.IssueMilestone{ID: item.MilestoneID, Title: milestoneTitle.String, Closed: milestoneClosed.Int64 != 0}
	}
	if item.AssigneeID != "" {
		item.Assignee = &core.IssueAssignee{ID: item.AssigneeID, DisplayName: assigneeName.String, Email: assigneeEmail.String}
	}
	return item, err
}

func detailedWorkItemByID(ctx context.Context, queryer planningQueryer, projectID, itemID string) (core.WorkItem, error) {
	item, err := scanDetailedWorkItem(queryer.QueryRowContext(ctx, detailedWorkItemSelect+` WHERE project_id = ? AND id = ?`, projectID, itemID))
	if errors.Is(err, sql.ErrNoRows) {
		return core.WorkItem{}, core.ErrNotFound
	}
	if err != nil {
		return core.WorkItem{}, err
	}
	items := []core.WorkItem{item}
	if err := loadWorkItemLabels(ctx, queryer, items); err != nil {
		return core.WorkItem{}, err
	}
	return items[0], nil
}

func loadWorkItemLabels(ctx context.Context, queryer planningQueryer, items []core.WorkItem) error {
	if len(items) == 0 {
		return nil
	}
	byID := make(map[string]int, len(items))
	placeholders := make([]string, len(items))
	args := make([]any, len(items))
	for index := range items {
		byID[items[index].ID] = index
		placeholders[index] = "?"
		args[index] = items[index].ID
	}
	rows, err := queryer.QueryContext(ctx, `SELECT links.work_item_id, labels.id, labels.project_id, labels.name, labels.color, labels.created_at
		FROM work_item_labels links JOIN project_labels labels ON labels.id = links.label_id
		WHERE links.work_item_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY labels.name`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var itemID string
		var label core.ProjectLabel
		var created int64
		if err := rows.Scan(&itemID, &label.ID, &label.ProjectID, &label.Name, &label.Color, &created); err != nil {
			return err
		}
		label.CreatedAt = time.Unix(created, 0).UTC()
		if index, ok := byID[itemID]; ok {
			items[index].Labels = append(items[index].Labels, label)
		}
	}
	return rows.Err()
}

func validatePlanningReferences(ctx context.Context, queryer queryRower, projectID, milestoneID string, labelIDs []string) (any, []string, error) {
	var milestone any
	if strings.TrimSpace(milestoneID) != "" {
		var valid int
		if err := queryer.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_milestones WHERE id = ? AND project_id = ?)`, milestoneID, projectID).Scan(&valid); err != nil {
			return nil, nil, err
		}
		if valid == 0 {
			return nil, nil, core.ErrConflict
		}
		milestone = milestoneID
	}
	unique := make([]string, 0, len(labelIDs))
	seen := map[string]bool{}
	for _, id := range labelIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	for _, id := range unique {
		var valid int
		if err := queryer.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_labels WHERE id = ? AND project_id = ?)`, id, projectID).Scan(&valid); err != nil {
			return nil, nil, err
		}
		if valid == 0 {
			return nil, nil, core.ErrConflict
		}
	}
	return milestone, unique, nil
}

func replaceWorkItemLabels(ctx context.Context, tx *sql.Tx, itemID string, labelIDs []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_item_labels WHERE work_item_id = ?`, itemID); err != nil {
		return err
	}
	for _, id := range labelIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_labels (work_item_id, label_id) VALUES (?, ?)`, itemID, id); err != nil {
			return err
		}
	}
	return nil
}

func describeDetailedWorkItemChange(previous, current core.WorkItem) string {
	detail := describeWorkItemChange(previous, current)
	var changes []string
	if detail != "" {
		changes = append(changes, detail)
	}
	if previous.AcceptanceNotes != current.AcceptanceNotes {
		changes = append(changes, "Updated the acceptance notes")
	}
	if !sameTime(previous.DueAt, current.DueAt) {
		changes = append(changes, "Changed the due date")
	}
	if previous.MilestoneID != current.MilestoneID {
		changes = append(changes, "Changed the milestone")
	}
	if labelSignature(previous.Labels) != labelSignature(current.Labels) {
		changes = append(changes, "Changed the labels")
	}
	return strings.Join(changes, "; ")
}

func sameTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func labelSignature(labels []core.ProjectLabel) string {
	values := make([]string, len(labels))
	for index, label := range labels {
		values[index] = label.ID
	}
	return strings.Join(values, ",")
}

// nullable stores an empty reference as NULL.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func unixOrNil(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().Unix()
}

func (s *Store) ListProjectLabels(ctx context.Context, projectID string) ([]core.ProjectLabel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project_id, name, color, created_at FROM project_labels WHERE project_id = ? ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var labels []core.ProjectLabel
	for rows.Next() {
		var label core.ProjectLabel
		var created int64
		if err := rows.Scan(&label.ID, &label.ProjectID, &label.Name, &label.Color, &created); err != nil {
			return nil, err
		}
		label.CreatedAt = time.Unix(created, 0).UTC()
		labels = append(labels, label)
	}
	return labels, rows.Err()
}

func (s *Store) CreateProjectLabel(ctx context.Context, projectID, name, color string) (core.ProjectLabel, error) {
	label := core.ProjectLabel{ID: uuid.NewString(), ProjectID: projectID, Name: strings.TrimSpace(name), Color: strings.ToLower(color), CreatedAt: s.now().UTC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_labels (id, project_id, name, color, created_at) VALUES (?, ?, ?, ?, ?)`,
		label.ID, label.ProjectID, label.Name, label.Color, label.CreatedAt.Unix())
	return label, classify(err)
}

func (s *Store) DeleteProjectLabel(ctx context.Context, projectID, labelID string) error {
	return deleteScoped(s.db.ExecContext(ctx, `DELETE FROM project_labels WHERE id = ? AND project_id = ?`, labelID, projectID))
}

func (s *Store) ListProjectMilestones(ctx context.Context, projectID string) ([]core.ProjectMilestone, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project_id, title, description, due_at, closed, created_at FROM project_milestones WHERE project_id = ? ORDER BY closed, due_at, title`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var milestones []core.ProjectMilestone
	for rows.Next() {
		milestone, err := scanMilestone(rows)
		if err != nil {
			return nil, err
		}
		milestones = append(milestones, milestone)
	}
	return milestones, rows.Err()
}

func (s *Store) CreateProjectMilestone(ctx context.Context, projectID, title, description string, dueAt *time.Time) (core.ProjectMilestone, error) {
	milestone := core.ProjectMilestone{ID: uuid.NewString(), ProjectID: projectID, Title: strings.TrimSpace(title), Description: strings.TrimSpace(description), DueAt: dueAt, CreatedAt: s.now().UTC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_milestones (id, project_id, title, description, due_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		milestone.ID, milestone.ProjectID, milestone.Title, milestone.Description, unixOrNil(dueAt), milestone.CreatedAt.Unix())
	return milestone, classify(err)
}

func (s *Store) UpdateProjectMilestone(ctx context.Context, projectID, milestoneID, title, description string, dueAt *time.Time, closed bool) (core.ProjectMilestone, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE project_milestones SET title = ?, description = ?, due_at = ?, closed = ? WHERE id = ? AND project_id = ?`,
		strings.TrimSpace(title), strings.TrimSpace(description), unixOrNil(dueAt), boolInt(closed), milestoneID, projectID)
	if err != nil {
		return core.ProjectMilestone{}, classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ProjectMilestone{}, core.ErrNotFound
	}
	milestone, err := scanMilestone(s.db.QueryRowContext(ctx, `SELECT id, project_id, title, description, due_at, closed, created_at FROM project_milestones WHERE id = ?`, milestoneID))
	return milestone, err
}

func (s *Store) DeleteProjectMilestone(ctx context.Context, projectID, milestoneID string) error {
	return deleteScoped(s.db.ExecContext(ctx, `DELETE FROM project_milestones WHERE id = ? AND project_id = ?`, milestoneID, projectID))
}

func scanMilestone(row scanner) (core.ProjectMilestone, error) {
	var milestone core.ProjectMilestone
	var due sql.NullInt64
	var closed int
	var created int64
	err := row.Scan(&milestone.ID, &milestone.ProjectID, &milestone.Title, &milestone.Description, &due, &closed, &created)
	milestone.Closed = closed != 0
	milestone.CreatedAt = time.Unix(created, 0).UTC()
	if due.Valid {
		value := time.Unix(due.Int64, 0).UTC()
		milestone.DueAt = &value
	}
	return milestone, err
}

// workItemNumber finds the project-local number of an issue in a project.
func (s *Store) workItemNumber(ctx context.Context, projectID, itemID string) (int64, error) {
	var number int64
	err := s.db.QueryRowContext(ctx, `SELECT number FROM work_items WHERE project_id = ? AND id = ?`, projectID, itemID).Scan(&number)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, core.ErrNotFound
	}
	return number, err
}

func (s *Store) ListWorkItemComments(ctx context.Context, projectID, itemID string) ([]core.WorkItemComment, error) {
	number, err := s.workItemNumber(ctx, projectID, itemID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT comments.id, comments.work_item_id, comments.body, comments.created_at, `+historicalUserColumns+`
		FROM work_item_comments comments LEFT JOIN users u ON u.id = comments.author_id
		WHERE comments.work_item_id = ? ORDER BY comments.created_at, comments.id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var comments []core.WorkItemComment
	for rows.Next() {
		var comment core.WorkItemComment
		var commentCreated, userCreated int64
		var disabled int
		if err := rows.Scan(&comment.ID, &comment.WorkItemID, &comment.Body, &commentCreated, &comment.Author.ID, &comment.Author.Email,
			&comment.Author.DisplayName, &comment.Author.Role, &disabled, &userCreated); err != nil {
			return nil, err
		}
		comment.Author.Disabled = disabled != 0
		comment.Author.CreatedAt = time.Unix(userCreated, 0).UTC()
		comment.CreatedAt = time.Unix(commentCreated, 0).UTC()
		comment.IssueNumber = number
		comments = append(comments, comment)
	}
	return comments, rows.Err()
}

func (s *Store) CreateWorkItemComment(ctx context.Context, projectID, itemID, authorID, body string) (core.WorkItemComment, error) {
	number, err := s.workItemNumber(ctx, projectID, itemID)
	if err != nil {
		return core.WorkItemComment{}, err
	}
	comment := core.WorkItemComment{ID: uuid.NewString(), WorkItemID: itemID, Body: strings.TrimSpace(body), CreatedAt: s.now().UTC(), IssueNumber: number}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO work_item_comments (id, work_item_id, author_id, body, created_at) VALUES (?, ?, ?, ?, ?)`,
		comment.ID, itemID, authorID, comment.Body, comment.CreatedAt.Unix()); err != nil {
		return core.WorkItemComment{}, classify(err)
	}
	author, err := s.UserByID(ctx, authorID)
	comment.Author = author
	return comment, err
}

func (s *Store) DeleteWorkItemComment(ctx context.Context, projectID, itemID, commentID, actorID string, isAdmin bool) error {
	query := `DELETE FROM work_item_comments WHERE id = ? AND work_item_id = ?
		AND EXISTS(SELECT 1 FROM work_items WHERE id = ? AND project_id = ?)`
	args := []any{commentID, itemID, itemID, projectID}
	if !isAdmin {
		query += ` AND author_id = ?`
		args = append(args, actorID)
	}
	return deleteScoped(s.db.ExecContext(ctx, query, args...))
}

// DeleteWorkItem removes one project-scoped issue. Foreign keys cascade its
// discussion, activity, and label associations; project issue numbers do not
// change or get reused.
func (s *Store) DeleteWorkItem(ctx context.Context, projectID, itemID string) error {
	return deleteScoped(s.db.ExecContext(ctx, `DELETE FROM work_items WHERE id = ? AND project_id = ?`, itemID, projectID))
}

func deleteScoped(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) RecordAudit(ctx context.Context, actorID, action, targetType, targetID, targetName, detail string) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_events (id, actor_id, action, target_type, target_id, target_name, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), actor, action, targetType, targetID, targetName, detail, s.now().Unix())
	return err
}

func (s *Store) ListAudit(ctx context.Context) ([]core.AuditEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT events.id, events.action, events.target_type, events.target_id, events.target_name, events.detail, events.created_at,
		COALESCE(u.id, CASE WHEN events.actor_deleted = 1 THEN '' END), COALESCE(u.email, ''), COALESCE(u.display_name, 'Deleted user'), COALESCE(u.role, 'user'), COALESCE(u.disabled, 1), COALESCE(u.created_at, 0)
		FROM audit_events events LEFT JOIN users u ON u.id = events.actor_id ORDER BY events.created_at DESC, events.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []core.AuditEvent
	for rows.Next() {
		var event core.AuditEvent
		var actorID, email, displayName, role sql.NullString
		var disabled, actorCreated sql.NullInt64
		var created int64
		if err := rows.Scan(&event.ID, &event.Action, &event.TargetType, &event.TargetID, &event.TargetName, &event.Detail, &created,
			&actorID, &email, &displayName, &role, &disabled, &actorCreated); err != nil {
			return nil, err
		}
		event.CreatedAt = time.Unix(created, 0).UTC()
		if actorID.Valid {
			event.Actor = &core.User{ID: actorID.String, Email: email.String, DisplayName: displayName.String, Role: core.Role(role.String), Disabled: disabled.Int64 != 0, CreatedAt: time.Unix(actorCreated.Int64, 0).UTC()}
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
