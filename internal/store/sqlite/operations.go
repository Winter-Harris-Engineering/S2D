package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"s2d/internal/core"
)

func (s *Store) ResetUserPassword(ctx context.Context, userID, passwordHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteOrganization(ctx context.Context, organizationID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var dependents int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM teams WHERE organization_id = ?) +
		(SELECT COUNT(*) FROM projects WHERE organization_id = ?)`, organizationID, organizationID).Scan(&dependents); err != nil {
		return err
	}
	if dependents != 0 {
		return core.ErrResourceNotEmpty
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM organizations WHERE id = ?`, organizationID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) DeleteTeam(ctx context.Context, teamID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var organizationID string
	if err := tx.QueryRowContext(ctx, `SELECT organization_id FROM teams WHERE id = ?`, teamID).Scan(&organizationID); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	memberRows, err := tx.QueryContext(ctx, `SELECT user_id FROM team_members WHERE team_id = ?`, teamID)
	if err != nil {
		return err
	}
	var memberIDs []string
	for memberRows.Next() {
		var id string
		if err := memberRows.Scan(&id); err != nil {
			memberRows.Close()
			return err
		}
		memberIDs = append(memberIDs, id)
	}
	if err := memberRows.Err(); err != nil {
		memberRows.Close()
		return err
	}
	_ = memberRows.Close()
	projectRows, err := tx.QueryContext(ctx, `SELECT project_id FROM project_team_access WHERE team_id = ?`, teamID)
	if err != nil {
		return err
	}
	var projectIDs []string
	for projectRows.Next() {
		var id string
		if err := projectRows.Scan(&id); err != nil {
			projectRows.Close()
			return err
		}
		projectIDs = append(projectIDs, id)
	}
	if err := projectRows.Err(); err != nil {
		projectRows.Close()
		return err
	}
	_ = projectRows.Close()
	if _, err := tx.ExecContext(ctx, `DELETE FROM teams WHERE id = ?`, teamID); err != nil {
		return err
	}
	for _, projectID := range projectIDs {
		if err := clearIneligibleAssignments(ctx, tx, "", projectID, s.now().Unix()); err != nil {
			return err
		}
	}
	for _, userID := range memberIDs {
		if err := s.finalizeOrganizationExit(ctx, tx, organizationID, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteProject(ctx context.Context, projectID string) error {
	return deleteScoped(s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, projectID))
}

func (s *Store) TransferProjectOwner(ctx context.Context, projectID, newOwnerID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var organizationID, oldOwnerID string
	if err := tx.QueryRowContext(ctx, `SELECT organization_id, owner_id FROM projects WHERE id = ?`, projectID).Scan(&organizationID, &oldOwnerID); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	if oldOwnerID == newOwnerID {
		return core.ErrConflict
	}
	eligible, err := eligibleOrganizationMember(ctx, tx, organizationID, newOwnerID)
	if err != nil {
		return err
	}
	if !eligible {
		return core.ErrForbidden
	}
	now := s.now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE project_members SET role = 'editor' WHERE project_id = ? AND user_id = ?`, projectID, oldOwnerID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_members (project_id, user_id, role, created_at) VALUES (?, ?, 'owner', ?)
		ON CONFLICT(project_id, user_id) DO UPDATE SET role = 'owner'`, projectID, newOwnerID, now); err != nil {
		return classify(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET owner_id = ? WHERE id = ?`, newOwnerID, projectID); err != nil {
		return classify(err)
	}
	return tx.Commit()
}

func (s *Store) Ready(ctx context.Context) error {
	var value int
	return s.db.QueryRowContext(ctx, `SELECT 1`).Scan(&value)
}

// Verify checks a restored database after all supported migrations have run.
func (s *Store) Verify(ctx context.Context) error {
	var integrity string
	if err := s.db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("integrity check: %w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("integrity check: %s", integrity)
	}
	rows, err := s.db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign key check found invalid references")
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	return nil
}
func (s *Store) Backup(ctx context.Context, destination string) error {
	clean, err := operationAbs(destination)
	if err != nil {
		return err
	}
	if _, err := operationStat(clean); err == nil {
		return errors.New("backup destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := operationMkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, clean); err != nil {
		return fmt.Errorf("create backup: %w", err)
	}
	return operationChmod(clean, 0o600)
}

// Restore copies a verified SQLite backup into a database path. It refuses to
// overwrite any existing path so rollback always remains an explicit action.
func Restore(source, destination string) error {
	if _, err := operationStat(destination); err == nil {
		return errors.New("restore destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	input, err := restoreOpenInput(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := operationMkdirAll(filepath.Dir(destination), 0o750); err != nil {
		return err
	}
	output, err := restoreOpenOutput(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := restoreCopy(output, input); err != nil {
		restoreClose(output)
		restoreRemove(destination)
		return err
	}
	if err := restoreClose(output); err != nil {
		restoreRemove(destination)
		return err
	}
	restored, err := restoreOpenDatabase(destination)
	if err != nil {
		restoreRemove(destination)
		return fmt.Errorf("verify restored database: %w", err)
	}
	if err := restored.Verify(context.Background()); err != nil {
		_ = restored.Close()
		restoreRemove(destination)
		return fmt.Errorf("verify restored database: %w", err)
	}
	return restored.Close()
}
