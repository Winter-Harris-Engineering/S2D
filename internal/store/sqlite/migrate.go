package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{1, "database", initialMigration},
	{2, "organization tenancy", organizationTenancyMigration},
	{3, "work items", workItemsMigration},
	{4, "work item activity", workItemActivityMigration},
	{5, "project team access", projectTeamAccessMigration},
	{6, "collaboration and operations", collaborationOperationsMigration},
	{7, "reserved issue numbers", issueNumberReservationsMigration},
	{8, "Entra sign-in", entraSSOMigration},
	{9, "SSO Azure cloud", ssoCloudMigration},
	{10, "User deletion with retained history", userDeletionMigration},
	{11, "GitHub sign-in", githubSSOMigration},
	{12, "Update settings", updateSettingsMigration},
	{13, "Issue versions", workItemVersionsMigration},
}

func applyMigrations(ctx context.Context, db *sql.DB, now func() time.Time) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("create migration ledger: %w", err)
	}
	var latest sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&latest); err != nil {
		return fmt.Errorf("inspect migration version: %w", err)
	}
	if latest.Valid && latest.Int64 > int64(migrations[len(migrations)-1].version) {
		return fmt.Errorf("database schema version %d is newer than this server supports (%d)", latest.Int64, migrations[len(migrations)-1].version)
	}
	if err := adoptLegacySchema(ctx, db, now); err != nil {
		return err
	}
	for _, item := range migrations {
		var applied int
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = ?)`, item.version).Scan(&applied); err != nil {
			return fmt.Errorf("inspect migration %s: %w", item.name, err)
		}
		if applied != 0 {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", item.name, err)
		}
		if _, err := tx.ExecContext(ctx, item.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrate %s: %w", item.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, item.version, item.name, now().Unix()); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %s: %w", item.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", item.name, err)
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT id, email, display_name, role, disabled, created_at FROM users LIMIT 0`)
	if err != nil {
		return fmt.Errorf("migrate schema validation: %w", err)
	}
	return rows.Close()
}

// Releases before the migration ledger ran migrations 1 through 5 on every
// startup; those scripts are idempotent. Migration 6 added ALTER TABLE steps,
// so its distinctive project_labels table marks a fully current legacy schema.
func adoptLegacySchema(ctx context.Context, db *sql.DB, now func() time.Time) error {
	var recorded int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&recorded); err != nil {
		return fmt.Errorf("inspect migration ledger: %w", err)
	}
	if recorded != 0 {
		return nil
	}
	var currentSchema int
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'project_labels')`).Scan(&currentSchema); err != nil {
		return fmt.Errorf("inspect legacy schema: %w", err)
	}
	if currentSchema == 0 {
		return nil
	}
	for _, item := range migrations[:6] {
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, item.version, item.name, now().Unix()); err != nil {
			return fmt.Errorf("adopt migration %s: %w", item.name, err)
		}
	}
	return nil
}
