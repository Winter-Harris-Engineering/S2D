package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"s2d/internal/core"
)

// UpdateSettings returns the saved release source, or the official repository
// with automatic checks enabled when none has been saved.
func (s *Store) UpdateSettings(ctx context.Context) (core.UpdateSettings, error) {
	settings := core.UpdateSettings{Repository: core.DefaultReleaseRepository, AutomaticChecks: true}
	err := s.db.QueryRowContext(ctx, `SELECT repository, automatic_checks, encrypted_token FROM update_settings WHERE id = 1`).Scan(&settings.Repository, &settings.AutomaticChecks, &settings.Token)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	return settings, err
}

func (s *Store) SaveUpdateSettings(ctx context.Context, settings core.UpdateSettings) error {
	token := settings.Token
	if token == nil {
		token = []byte{}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO update_settings (id, repository, automatic_checks, encrypted_token) VALUES (1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET repository = excluded.repository, automatic_checks = excluded.automatic_checks, encrypted_token = excluded.encrypted_token`,
		settings.Repository, settings.AutomaticChecks, token)
	return err
}
