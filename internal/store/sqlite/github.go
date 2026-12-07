package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"s2d/internal/core"
)

func (s *Store) GitHubConfiguration(ctx context.Context) (core.GitHubConfiguration, error) {
	cfg := core.GitHubConfiguration{Mode: "public"}
	err := s.db.QueryRowContext(ctx, `SELECT enabled, mode, enterprise_url, client_id, encrypted_secret, revision FROM github_configuration WHERE id = 1`).Scan(&cfg.Enabled, &cfg.Mode, &cfg.EnterpriseURL, &cfg.ClientID, &cfg.Secret, &cfg.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	return cfg, err
}

func (s *Store) SaveGitHubConfiguration(ctx context.Context, cfg core.GitHubConfiguration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO github_configuration (id, enabled, mode, enterprise_url, client_id, encrypted_secret, revision) VALUES (1, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled, mode=excluded.mode, enterprise_url=excluded.enterprise_url, client_id=excluded.client_id, encrypted_secret=excluded.encrypted_secret, revision=excluded.revision`, cfg.Enabled, cfg.Mode, cfg.EnterpriseURL, cfg.ClientID, cfg.Secret, cfg.Revision); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM github_flows`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateGitHubFlow(ctx context.Context, flow core.SSOFlow) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM github_flows WHERE expires_at <= ?`, s.now().Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO github_flows (state_hash, verifier, return_to, link_user_id, session_hash, revision, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, flow.StateHash, flow.Verifier, flow.ReturnTo, flow.LinkUserID, flow.SessionHash, flow.Revision, flow.ExpiresAt.Unix())
	return err
}

func (s *Store) ConsumeGitHubFlow(ctx context.Context, stateHash string) (core.SSOFlow, error) {
	var flow core.SSOFlow
	var expires int64
	err := s.db.QueryRowContext(ctx, `DELETE FROM github_flows WHERE state_hash = ? RETURNING verifier, return_to, link_user_id, session_hash, revision, expires_at`, stateHash).Scan(&flow.Verifier, &flow.ReturnTo, &flow.LinkUserID, &flow.SessionHash, &flow.Revision, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return flow, core.ErrUnauthorized
	}
	if err != nil {
		return flow, err
	}
	flow.ExpiresAt = time.Unix(expires, 0)
	if !flow.ExpiresAt.After(s.now()) {
		return flow, core.ErrUnauthorized
	}
	return flow, nil
}

func (s *Store) HasGitHubIdentity(ctx context.Context, userID string) (bool, error) {
	var linked bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM github_identities WHERE user_id = ?)`, userID).Scan(&linked)
	return linked, err
}

// A GitHub numeric account ID and its instance origin identify a user. Email is
// profile data only; it never links an existing S2D account automatically.
func (s *Store) ResolveGitHubIdentity(ctx context.Context, identity core.SSOIdentity, linkUserID, revision, sessionHash string) (core.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.User{}, err
	}
	defer tx.Rollback()
	var enabled bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM github_configuration WHERE id = 1 AND enabled = 1 AND revision = ?)`, revision).Scan(&enabled); err != nil {
		return core.User{}, err
	}
	if !enabled {
		return core.User{}, core.ErrForbidden
	}
	var userID string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM github_identities WHERE issuer = ? AND subject = ?`, identity.Issuer, identity.Subject).Scan(&userID)
	newIdentity := errors.Is(err, sql.ErrNoRows)
	if err != nil && !newIdentity {
		return core.User{}, err
	}
	if linkUserID != "" {
		if !newIdentity && userID != linkUserID {
			return core.User{}, core.ErrConflict
		}
		userID = linkUserID
	}
	var user core.User
	if userID == "" {
		user = newUser(identity.Name, identity.Email, core.RoleUser, s.now())
		_, err = tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, password_hash, role, created_at) VALUES (?, ?, ?, '', ?, ?)`, user.ID, user.Email, user.DisplayName, user.Role, user.CreatedAt.Unix())
		if err != nil {
			return core.User{}, classify(err)
		}
	} else {
		user, err = scanUser(tx.QueryRowContext(ctx, `SELECT id, email, display_name, role, disabled, created_at FROM users WHERE id = ?`, userID))
		if errors.Is(err, sql.ErrNoRows) {
			return core.User{}, core.ErrNotFound
		}
		if err != nil {
			return core.User{}, err
		}
		if user.Disabled {
			return core.User{}, core.ErrForbidden
		}
		if linkUserID != "" {
			var validSession bool
			if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash = ? AND user_id = ? AND kind = 'browser' AND expires_at > ?)`, sessionHash, linkUserID, s.now().Unix()).Scan(&validSession); err != nil {
				return core.User{}, err
			}
			if !validSession {
				return core.User{}, core.ErrUnauthorized
			}
		}
		user.DisplayName, user.Email = strings.TrimSpace(identity.Name), normalizeEmail(identity.Email)
		if _, err = tx.ExecContext(ctx, `UPDATE users SET display_name = ?, email = ? WHERE id = ?`, user.DisplayName, user.Email, user.ID); err != nil {
			return core.User{}, classify(err)
		}
	}
	if newIdentity {
		if _, err = tx.ExecContext(ctx, `INSERT INTO github_identities (issuer, subject, user_id) VALUES (?, ?, ?)`, identity.Issuer, identity.Subject, user.ID); err != nil {
			return core.User{}, classify(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return core.User{}, err
	}
	return user, nil
}
