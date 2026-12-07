package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"s2d/internal/core"
)

func (s *Store) SSOConfiguration(ctx context.Context) (core.SSOConfiguration, error) {
	result := core.SSOConfiguration{Cloud: core.AzurePublic}
	err := s.db.QueryRowContext(ctx, `SELECT enabled, tenant_id, client_id, encrypted_secret, revision, cloud FROM sso_configuration WHERE id = 1`).Scan(&result.Enabled, &result.TenantID, &result.ClientID, &result.Secret, &result.Revision, &result.Cloud)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	return result, err
}

func (s *Store) SaveSSOConfiguration(ctx context.Context, cfg core.SSOConfiguration) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO sso_configuration (id, enabled, tenant_id, client_id, encrypted_secret, revision, cloud) VALUES (1, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled, tenant_id=excluded.tenant_id, client_id=excluded.client_id, encrypted_secret=excluded.encrypted_secret, revision=excluded.revision, cloud=excluded.cloud`, cfg.Enabled, cfg.TenantID, cfg.ClientID, cfg.Secret, cfg.Revision, cfg.Cloud); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sso_flows`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateSSOFlow(ctx context.Context, flow core.SSOFlow) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sso_flows WHERE expires_at <= ?`, s.now().Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sso_flows (state_hash, nonce, verifier, return_to, link_user_id, session_hash, revision, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, flow.StateHash, flow.Nonce, flow.Verifier, flow.ReturnTo, flow.LinkUserID, flow.SessionHash, flow.Revision, flow.ExpiresAt.Unix())
	return err
}

func (s *Store) ConsumeSSOFlow(ctx context.Context, stateHash string) (core.SSOFlow, error) {
	var flow core.SSOFlow
	var expires int64
	err := s.db.QueryRowContext(ctx, `DELETE FROM sso_flows WHERE state_hash = ? RETURNING nonce, verifier, return_to, link_user_id, session_hash, revision, expires_at`, stateHash).Scan(&flow.Nonce, &flow.Verifier, &flow.ReturnTo, &flow.LinkUserID, &flow.SessionHash, &flow.Revision, &expires)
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

func (s *Store) HasSSOIdentity(ctx context.Context, userID string) (bool, error) {
	var linked bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sso_identities WHERE user_id = ?)`, userID).Scan(&linked)
	return linked, err
}

// ResolveSSOIdentity binds by issuer/subject, never by email. Linking an existing
// user revalidates the initiating browser session in the binding transaction so
// revocation during the provider exchange cannot authorize a new identity.
func (s *Store) ResolveSSOIdentity(ctx context.Context, identity core.SSOIdentity, linkUserID, revision, sessionHash string) (core.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.User{}, err
	}
	defer tx.Rollback()
	var enabled bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sso_configuration WHERE id = 1 AND enabled = 1 AND revision = ?)`, revision).Scan(&enabled); err != nil {
		return core.User{}, err
	}
	if !enabled {
		return core.User{}, core.ErrForbidden
	}
	var userID string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM sso_identities WHERE issuer = ? AND subject = ?`, identity.Issuer, identity.Subject).Scan(&userID)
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
		if _, err = tx.ExecContext(ctx, `INSERT INTO sso_identities (issuer, subject, user_id) VALUES (?, ?, ?)`, identity.Issuer, identity.Subject, user.ID); err != nil {
			return core.User{}, classify(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return core.User{}, err
	}
	return user, nil
}
