package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"s2d/internal/core"
)

// DeleteUser removes authentication and access while retaining authored work.
// Ownership, administrator protection, cleanup and the audit event are atomic.
func (s *Store) DeleteUser(ctx context.Context, userID, actorID string) error {
	if userID == actorID {
		return core.ErrDeleteSelf
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	user, err := scanUser(tx.QueryRowContext(ctx, `SELECT id, email, display_name, role, disabled, created_at FROM users WHERE id = ?`, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	}
	if err != nil {
		return err
	}
	if user.Role == core.RoleAdmin && !user.Disabled {
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&admins); err != nil {
			return err
		}
		if admins <= 1 {
			return core.ErrLastActiveAdmin
		}
	}
	var ownsProjects bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE owner_id = ?)`, userID).Scan(&ownsProjects); err != nil {
		return err
	}
	if ownsProjects {
		return core.ErrUserOwnsProjects
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sso_flows WHERE link_user_id = ? OR session_hash IN (SELECT token_hash FROM sessions WHERE user_id = ?)`, userID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET assignee_id = NULL, updated_at = ?, version = version + 1 WHERE assignee_id = ?`, s.now().Unix(), userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE audit_events SET actor_deleted = 1 WHERE actor_id = ?`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events (id, actor_id, action, target_type, target_id, target_name, detail, created_at) VALUES (?, ?, 'user.deleted', 'user', ?, ?, 'Removed account, sign-in credentials and access; retained authored history', ?)`, uuid.NewString(), actorID, userID, user.DisplayName, s.now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// Preserve the existing actor/author API shape for older clients. This is a
// display placeholder, not an account: it has no ID, email or active access.
const historicalUserColumns = `COALESCE(u.id, ''), COALESCE(u.email, ''), COALESCE(u.display_name, 'Deleted user'), COALESCE(u.role, 'user'), COALESCE(u.disabled, 1), COALESCE(u.created_at, 0)`
