package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"s2d/internal/core"
)

//go:embed migrations/001_initial.sql
var initialMigration string

//go:embed migrations/002_organization_tenancy.sql
var organizationTenancyMigration string

//go:embed migrations/003_work_items.sql
var workItemsMigration string

//go:embed migrations/004_work_item_activity.sql
var workItemActivityMigration string

//go:embed migrations/005_project_team_access.sql
var projectTeamAccessMigration string

//go:embed migrations/006_collaboration_operations.sql
var collaborationOperationsMigration string

//go:embed migrations/007_issue_number_reservations.sql
var issueNumberReservationsMigration string

//go:embed migrations/008_entra_sso.sql
var entraSSOMigration string

//go:embed migrations/009_sso_cloud.sql
var ssoCloudMigration string

//go:embed migrations/010_user_deletion.sql
var userDeletionMigration string

//go:embed migrations/011_github_sso.sql
var githubSSOMigration string

//go:embed migrations/012_update_settings.sql
var updateSettingsMigration string

//go:embed migrations/013_work_item_versions.sql
var workItemVersionsMigration string

type Store struct {
	db  *sql.DB
	now func() time.Time
}

type AuthUser struct {
	User         core.User
	PasswordHash string
}

type DeviceAuthorization struct {
	UserCode  string
	ExpiresAt time.Time
	Approved  bool
	Consumed  bool
	Granted   bool
	UserID    string
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path is required")
	}
	var dsn string
	if path == ":memory:" {
		dsn = "file:s2d?mode=memory&cache=shared&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	} else {
		dsn = "file:" + url.PathEscape(path) + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}
	db, _ := sql.Open("sqlite", dsn)
	db.SetMaxOpenConns(1)
	store := &Store{db: db, now: time.Now}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	if err := applyMigrations(ctx, db, store.now); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) SetupRequired(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return false, fmt.Errorf("count users: %w", err)
	}
	return count == 0, nil
}

func (s *Store) BootstrapAdmin(ctx context.Context, displayName, email, passwordHash string) (core.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.User{}, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return core.User{}, err
	}
	if count != 0 {
		return core.User{}, core.ErrSetupCompleted
	}
	user := newUser(displayName, email, core.RoleAdmin, s.now())
	if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		user.ID, user.Email, user.DisplayName, passwordHash, user.Role, user.CreatedAt.Unix()); err != nil {
		return core.User{}, classify(err)
	}
	if err := tx.Commit(); err != nil {
		return core.User{}, err
	}
	return user, nil
}

func (s *Store) CreateUser(ctx context.Context, displayName, email, passwordHash string, role core.Role) (core.User, error) {
	user := newUser(displayName, email, role, s.now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, email, display_name, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		user.ID, user.Email, user.DisplayName, passwordHash, user.Role, user.CreatedAt.Unix())
	if err != nil {
		return core.User{}, classify(err)
	}
	return user, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]core.User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, display_name, role, disabled, created_at FROM users ORDER BY display_name, email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []core.User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) UserByEmail(ctx context.Context, email string) (AuthUser, error) {
	var result AuthUser
	var disabled int
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, email, display_name, password_hash, role, disabled, created_at FROM users WHERE email = ?`, normalizeEmail(email)).
		Scan(&result.User.ID, &result.User.Email, &result.User.DisplayName, &result.PasswordHash, &result.User.Role, &disabled, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthUser{}, core.ErrNotFound
	}
	result.User.Disabled = disabled != 0
	result.User.CreatedAt = time.Unix(created, 0).UTC()
	return result, err
}

func (s *Store) UserByID(ctx context.Context, id string) (core.User, error) {
	var user core.User
	var disabled int
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, email, display_name, role, disabled, created_at FROM users WHERE id = ?`, id).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role, &disabled, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return core.User{}, core.ErrNotFound
	}
	user.Disabled = disabled != 0
	user.CreatedAt = time.Unix(created, 0).UTC()
	return user, err
}

func (s *Store) AuthUserByID(ctx context.Context, id string) (AuthUser, error) {
	var result AuthUser
	var disabled int
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, email, display_name, password_hash, role, disabled, created_at FROM users WHERE id = ?`, id).
		Scan(&result.User.ID, &result.User.Email, &result.User.DisplayName, &result.PasswordHash, &result.User.Role, &disabled, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthUser{}, core.ErrNotFound
	}
	result.User.Disabled = disabled != 0
	result.User.CreatedAt = time.Unix(created, 0).UTC()
	return result, err
}

func (s *Store) UpdateAccount(ctx context.Context, id, displayName, email string) (core.User, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE users SET display_name = ?, email = ? WHERE id = ?`, strings.TrimSpace(displayName), normalizeEmail(email), id)
	if err != nil {
		return core.User{}, classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.User{}, core.ErrNotFound
	}
	return s.UserByID(ctx, id)
}

func (s *Store) UpdatePassword(ctx context.Context, id, passwordHash, currentSessionHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, id)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, id, currentSessionHash); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) UpdateUser(ctx context.Context, id string, role core.Role, disabled bool) (core.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.User{}, err
	}
	defer tx.Rollback()
	var oldRole core.Role
	var oldDisabled int
	if err := tx.QueryRowContext(ctx, `SELECT role, disabled FROM users WHERE id = ?`, id).Scan(&oldRole, &oldDisabled); errors.Is(err, sql.ErrNoRows) {
		return core.User{}, core.ErrNotFound
	} else if err != nil {
		return core.User{}, err
	}
	if oldRole == core.RoleAdmin && oldDisabled == 0 && (role != core.RoleAdmin || disabled) {
		var activeAdmins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&activeAdmins); err != nil {
			return core.User{}, err
		}
		if activeAdmins <= 1 {
			return core.User{}, errors.New("at least one active administrator is required")
		}
	}
	if oldRole == core.RoleAdmin && role == core.RoleUser {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO organization_members (organization_id, user_id, created_at)
			SELECT DISTINCT organization_id, owner_id, ? FROM projects WHERE owner_id = ?`, s.now().Unix(), id); err != nil {
			return core.User{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET role = ?, disabled = ? WHERE id = ?`, role, boolInt(disabled), id); err != nil {
		return core.User{}, err
	}
	if disabled {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil {
			return core.User{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET assignee_id = NULL, updated_at = ?, version = version + 1 WHERE assignee_id = ?`, s.now().Unix(), id); err != nil {
			return core.User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return core.User{}, err
	}
	return s.UserByID(ctx, id)
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, userID, kind string, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, kind, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		tokenHash, userID, kind, expiresAt.Unix(), s.now().Unix())
	return err
}

func (s *Store) SessionUser(ctx context.Context, tokenHash string) (core.User, error) {
	var user core.User
	var disabled int
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, s.now().Unix()).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role, &disabled, &created)
	if errors.Is(err, sql.ErrNoRows) || disabled != 0 {
		return core.User{}, core.ErrUnauthorized
	}
	user.CreatedAt = time.Unix(created, 0).UTC()
	return user, err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) ListSessions(ctx context.Context, userID, currentSessionHash string) ([]core.Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT token_hash, kind, expires_at, created_at FROM sessions
		WHERE user_id = ? AND expires_at > ? ORDER BY created_at DESC`, userID, s.now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []core.Session
	for rows.Next() {
		var session core.Session
		var expiresAt, createdAt int64
		if err := rows.Scan(&session.ID, &session.Kind, &expiresAt, &createdAt); err != nil {
			return nil, err
		}
		session.Current = session.ID == currentSessionHash
		session.ExpiresAt = time.Unix(expiresAt, 0).UTC()
		session.CreatedAt = time.Unix(createdAt, 0).UTC()
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

func (s *Store) DeleteUserSession(ctx context.Context, userID, sessionID string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash = ?`, userID, sessionID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteOtherSessions(ctx context.Context, userID, currentSessionHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`, userID, currentSessionHash)
	return err
}

func (s *Store) CreateOrganization(ctx context.Context, name string) (core.Organization, error) {
	org := core.Organization{ID: uuid.NewString(), Name: strings.TrimSpace(name), Slug: core.Slugify(name), CreatedAt: s.now().UTC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO organizations (id, name, slug, created_at) VALUES (?, ?, ?, ?)`, org.ID, org.Name, org.Slug, org.CreatedAt.Unix())
	return org, classify(err)
}

func (s *Store) UpdateOrganization(ctx context.Context, organizationID, name string) (core.Organization, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE organizations SET name = ?, slug = ? WHERE id = ?`, strings.TrimSpace(name), core.Slugify(name), organizationID)
	if err != nil {
		return core.Organization{}, classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.Organization{}, core.ErrNotFound
	}
	var organization core.Organization
	var created int64
	if err := s.db.QueryRowContext(ctx, `SELECT id, name, slug, created_at FROM organizations WHERE id = ?`, organizationID).
		Scan(&organization.ID, &organization.Name, &organization.Slug, &created); err != nil {
		return core.Organization{}, err
	}
	organization.CreatedAt = time.Unix(created, 0).UTC()
	return organization, nil
}

func (s *Store) ListOrganizations(ctx context.Context, userID string, isAdmin bool) ([]core.Organization, error) {
	query := `SELECT o.id, o.name, o.slug, o.created_at FROM organizations o
		WHERE EXISTS (SELECT 1 FROM organization_members om WHERE om.organization_id = o.id AND om.user_id = ?)
		OR EXISTS (SELECT 1 FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE t.organization_id = o.id AND tm.user_id = ?)
		ORDER BY o.name`
	args := []any{userID, userID}
	if isAdmin {
		query = `SELECT id, name, slug, created_at FROM organizations ORDER BY name`
		args = nil
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var organizations []core.Organization
	for rows.Next() {
		var org core.Organization
		var created int64
		if err := rows.Scan(&org.ID, &org.Name, &org.Slug, &created); err != nil {
			return nil, err
		}
		org.CreatedAt = time.Unix(created, 0).UTC()
		organizations = append(organizations, org)
	}
	return organizations, rows.Err()
}

func (s *Store) OrganizationForUser(ctx context.Context, organizationID, userID string, isAdmin bool) (core.Organization, error) {
	query := `SELECT o.id, o.name, o.slug, o.created_at FROM organizations o
		WHERE o.id = ? AND (
			EXISTS (SELECT 1 FROM organization_members om WHERE om.organization_id = o.id AND om.user_id = ?)
			OR EXISTS (SELECT 1 FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE t.organization_id = o.id AND tm.user_id = ?)
		)`
	args := []any{organizationID, userID, userID}
	if isAdmin {
		query = `SELECT id, name, slug, created_at FROM organizations WHERE id = ?`
		args = []any{organizationID}
	}
	var organization core.Organization
	var created int64
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&organization.ID, &organization.Name, &organization.Slug, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Organization{}, core.ErrNotFound
	}
	organization.CreatedAt = time.Unix(created, 0).UTC()
	return organization, err
}

func (s *Store) AddOrganizationMember(ctx context.Context, organizationID, userID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO organization_members (organization_id, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, organizationID, userID, s.now().Unix())
	return classify(err)
}

func (s *Store) ListDirectOrganizationMembers(ctx context.Context, organizationID string) ([]core.User, error) {
	return s.listOrganizationUsers(ctx, `SELECT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at
		FROM organization_members om JOIN users u ON u.id = om.user_id
		WHERE om.organization_id = ? ORDER BY u.display_name, u.email`, organizationID)
}

func (s *Store) ListOrganizationMembers(ctx context.Context, organizationID string) ([]core.User, error) {
	return s.listOrganizationUsers(ctx, `SELECT DISTINCT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at
		FROM users u
		WHERE u.disabled = 0 AND (
			EXISTS (SELECT 1 FROM organization_members om WHERE om.organization_id = ? AND om.user_id = u.id)
			OR EXISTS (SELECT 1 FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE t.organization_id = ? AND tm.user_id = u.id)
		)
		ORDER BY u.display_name, u.email`, organizationID, organizationID)
}

func (s *Store) ListOrganizationMemberships(ctx context.Context, organizationID string) ([]core.OrganizationMembership, error) {
	users, err := s.ListOrganizationMembers(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	memberships := make([]core.OrganizationMembership, len(users))
	byUserID := make(map[string]int, len(users))
	for index, user := range users {
		memberships[index] = core.OrganizationMembership{User: user, Teams: []core.Team{}}
		byUserID[user.ID] = index
	}
	direct, err := s.ListDirectOrganizationMembers(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	for _, user := range direct {
		if index, ok := byUserID[user.ID]; ok {
			memberships[index].Direct = true
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT tm.user_id, t.id, t.organization_id, t.name, t.slug, t.created_at
		FROM teams t JOIN team_members tm ON tm.team_id = t.id
		WHERE t.organization_id = ? ORDER BY t.name`, organizationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		var team core.Team
		var created int64
		if err := rows.Scan(&userID, &team.ID, &team.OrganizationID, &team.Name, &team.Slug, &created); err != nil {
			return nil, err
		}
		team.CreatedAt = time.Unix(created, 0).UTC()
		if index, ok := byUserID[userID]; ok {
			memberships[index].Teams = append(memberships[index].Teams, team)
		}
	}
	return memberships, rows.Err()
}

func (s *Store) listOrganizationUsers(ctx context.Context, query string, args ...any) ([]core.User, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []core.User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) RemoveOrganizationMember(ctx context.Context, organizationID, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM organization_members WHERE organization_id = ? AND user_id = ?`, organizationID, userID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if err := s.finalizeOrganizationExit(ctx, tx, organizationID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateTeam(ctx context.Context, organizationID, name string) (core.Team, error) {
	team := core.Team{ID: uuid.NewString(), OrganizationID: organizationID, Name: strings.TrimSpace(name), Slug: core.Slugify(name), CreatedAt: s.now().UTC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO teams (id, organization_id, name, slug, created_at) VALUES (?, ?, ?, ?, ?)`,
		team.ID, team.OrganizationID, team.Name, team.Slug, team.CreatedAt.Unix())
	return team, classify(err)
}

func (s *Store) ListTeams(ctx context.Context, userID string, isAdmin bool) ([]core.Team, error) {
	query := `SELECT t.id, t.organization_id, t.name, t.slug, t.created_at
		FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE tm.user_id = ? ORDER BY t.name`
	args := []any{userID}
	if isAdmin {
		query = `SELECT id, organization_id, name, slug, created_at FROM teams ORDER BY name`
		args = nil
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var teams []core.Team
	for rows.Next() {
		var team core.Team
		var created int64
		if err := rows.Scan(&team.ID, &team.OrganizationID, &team.Name, &team.Slug, &created); err != nil {
			return nil, err
		}
		team.CreatedAt = time.Unix(created, 0).UTC()
		teams = append(teams, team)
	}
	return teams, rows.Err()
}

func (s *Store) ListOrganizationTeams(ctx context.Context, organizationID string) ([]core.Team, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, organization_id, name, slug, created_at FROM teams WHERE organization_id = ? ORDER BY name`, organizationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var teams []core.Team
	for rows.Next() {
		var team core.Team
		var created int64
		if err := rows.Scan(&team.ID, &team.OrganizationID, &team.Name, &team.Slug, &created); err != nil {
			return nil, err
		}
		team.CreatedAt = time.Unix(created, 0).UTC()
		teams = append(teams, team)
	}
	return teams, rows.Err()
}

func (s *Store) AddTeamMember(ctx context.Context, teamID, userID string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO team_members (team_id, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, teamID, userID, s.now().Unix())
	return classify(err)
}

func (s *Store) ListTeamMembers(ctx context.Context, teamID string) ([]core.User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at
		FROM team_members tm JOIN users u ON u.id = tm.user_id WHERE tm.team_id = ? ORDER BY u.display_name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []core.User
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) RemoveTeamMember(ctx context.Context, teamID, userID string) error {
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
	result, err := tx.ExecContext(ctx, `DELETE FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if err := clearIneligibleAssignments(ctx, tx, userID, "", s.now().Unix()); err != nil {
		return err
	}
	if err := s.finalizeOrganizationExit(ctx, tx, organizationID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) finalizeOrganizationExit(ctx context.Context, tx *sql.Tx, organizationID, userID string) error {
	member, err := effectiveOrganizationMember(ctx, tx, organizationID, userID)
	if err != nil || member {
		return err
	}
	var role core.Role
	if err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, userID).Scan(&role); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	if role != core.RoleAdmin {
		var owned int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE organization_id = ? AND owner_id = ?`, organizationID, userID).Scan(&owned); err != nil {
			return err
		}
		if owned > 0 {
			return core.ErrOwnerMembershipRequired
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work_items SET assignee_id = NULL, updated_at = ?, version = version + 1
		WHERE assignee_id = ? AND project_id IN (SELECT id FROM projects WHERE organization_id = ?)`, s.now().Unix(), userID, organizationID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM project_members
		WHERE user_id = ? AND role != 'owner' AND project_id IN (SELECT id FROM projects WHERE organization_id = ?)`, userID, organizationID)
	return err
}

func (s *Store) CreateProject(ctx context.Context, ownerID, organizationID string, isAdmin bool, name, description string) (core.Project, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.Project{}, err
	}
	defer tx.Rollback()
	var organizationExists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = ?)`, organizationID).Scan(&organizationExists); err != nil {
		return core.Project{}, err
	}
	if organizationExists == 0 {
		return core.Project{}, core.ErrNotFound
	}
	if !isAdmin {
		member, err := effectiveOrganizationMember(ctx, tx, organizationID, ownerID)
		if err != nil {
			return core.Project{}, err
		}
		if !member {
			return core.Project{}, core.ErrForbidden
		}
	}
	project := core.Project{ID: uuid.NewString(), OrganizationID: organizationID, Name: strings.TrimSpace(name), Slug: core.Slugify(name), Description: strings.TrimSpace(description), OwnerID: ownerID, CurrentRole: core.ProjectOwner, CreatedAt: s.now().UTC()}
	if _, err := tx.ExecContext(ctx, `INSERT INTO projects (id, organization_id, name, slug, description, owner_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		project.ID, project.OrganizationID, project.Name, project.Slug, project.Description, project.OwnerID, project.CreatedAt.Unix()); err != nil {
		return core.Project{}, classify(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_members (project_id, user_id, role, created_at) VALUES (?, ?, 'owner', ?)`, project.ID, ownerID, project.CreatedAt.Unix()); err != nil {
		return core.Project{}, classify(err)
	}
	if err := tx.Commit(); err != nil {
		return core.Project{}, err
	}
	return project, nil
}

func (s *Store) ListProjects(ctx context.Context, userID string, isAdmin bool) ([]core.Project, error) {
	query := `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id, pm.role, p.created_at
		FROM projects p JOIN project_user_access pm ON pm.project_id = p.id WHERE pm.user_id = ? ORDER BY p.name`
	args := []any{userID}
	if isAdmin {
		query = `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id,
			COALESCE(pm.role, 'viewer'), p.created_at FROM projects p LEFT JOIN project_user_access pm ON pm.project_id = p.id AND pm.user_id = ? ORDER BY p.name`
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var projects []core.Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

func (s *Store) ListOrganizationProjects(ctx context.Context, organizationID, userID string, isAdmin bool) ([]core.Project, error) {
	query := `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id, pm.role, p.created_at
		FROM projects p JOIN project_user_access pm ON pm.project_id = p.id
		WHERE p.organization_id = ? AND pm.user_id = ? ORDER BY p.name`
	args := []any{organizationID, userID}
	if isAdmin {
		query = `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id,
			COALESCE(pm.role, 'viewer'), p.created_at FROM projects p
			LEFT JOIN project_user_access pm ON pm.project_id = p.id AND pm.user_id = ?
			WHERE p.organization_id = ? ORDER BY p.name`
		args = []any{userID, organizationID}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var projects []core.Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

func (s *Store) ProjectForUser(ctx context.Context, projectID, userID string, isAdmin bool) (core.Project, error) {
	query := `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id, pm.role, p.created_at
		FROM projects p JOIN project_user_access pm ON pm.project_id = p.id WHERE p.id = ? AND pm.user_id = ?`
	if isAdmin {
		query = `SELECT p.id, p.organization_id, p.name, p.slug, p.description, p.owner_id,
			COALESCE(pm.role, 'viewer'), p.created_at FROM projects p LEFT JOIN project_user_access pm ON pm.project_id = p.id AND pm.user_id = ? WHERE p.id = ?`
		projectID, userID = userID, projectID
	}
	project, err := scanProject(s.db.QueryRowContext(ctx, query, projectID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return core.Project{}, core.ErrNotFound
	}
	return project, err
}

func (s *Store) ListProjectMembers(ctx context.Context, projectID string) ([]core.ProjectMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at, pm.role, pm.created_at
		FROM project_user_access pm JOIN users u ON u.id = pm.user_id
		WHERE pm.project_id = ? AND u.disabled = 0 ORDER BY u.display_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []core.ProjectMember
	for rows.Next() {
		var member core.ProjectMember
		var disabled int
		var userCreated, memberCreated int64
		if err := rows.Scan(&member.User.ID, &member.User.Email, &member.User.DisplayName, &member.User.Role, &disabled, &userCreated, &member.ProjectRole, &memberCreated); err != nil {
			return nil, err
		}
		member.User.Disabled = disabled != 0
		member.User.CreatedAt = time.Unix(userCreated, 0).UTC()
		member.CreatedAt = time.Unix(memberCreated, 0).UTC()
		members = append(members, member)
	}
	return members, rows.Err()
}

func (s *Store) ListDirectProjectMembers(ctx context.Context, projectID string) ([]core.ProjectMember, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.email, u.display_name, u.role, u.disabled, u.created_at, pm.role, pm.created_at
		FROM project_members pm JOIN users u ON u.id = pm.user_id WHERE pm.project_id = ? ORDER BY u.display_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjectMembers(rows)
}

func (s *Store) ListProjectTeams(ctx context.Context, projectID string) ([]core.ProjectTeamAccess, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id, t.organization_id, t.name, t.slug, t.created_at, access.role, access.created_at
		FROM project_team_access access JOIN teams t ON t.id = access.team_id
		WHERE access.project_id = ? ORDER BY t.name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var grants []core.ProjectTeamAccess
	for rows.Next() {
		var grant core.ProjectTeamAccess
		var teamCreated, grantCreated int64
		if err := rows.Scan(&grant.Team.ID, &grant.Team.OrganizationID, &grant.Team.Name, &grant.Team.Slug,
			&teamCreated, &grant.ProjectRole, &grantCreated); err != nil {
			return nil, err
		}
		grant.Team.CreatedAt = time.Unix(teamCreated, 0).UTC()
		grant.CreatedAt = time.Unix(grantCreated, 0).UTC()
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (s *Store) SetProjectTeam(ctx context.Context, projectID, teamID string, role core.ProjectRole) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var projectOrganizationID, teamOrganizationID string
	if err := tx.QueryRowContext(ctx, `SELECT organization_id FROM projects WHERE id = ?`, projectID).Scan(&projectOrganizationID); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT organization_id FROM teams WHERE id = ?`, teamID).Scan(&teamOrganizationID); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	if projectOrganizationID != teamOrganizationID {
		return core.ErrForbidden
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_team_access (project_id, team_id, role, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, team_id) DO UPDATE SET role = excluded.role`, projectID, teamID, role, s.now().Unix()); err != nil {
		return classify(err)
	}
	return tx.Commit()
}

func (s *Store) RemoveProjectTeam(ctx context.Context, projectID, teamID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM project_team_access WHERE project_id = ? AND team_id = ?`, projectID, teamID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if err := clearIneligibleAssignments(ctx, tx, "", projectID, s.now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetProjectMember(ctx context.Context, projectID, userID string, role core.ProjectRole) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var organizationID string
	if err := tx.QueryRowContext(ctx, `SELECT organization_id FROM projects WHERE id = ?`, projectID).Scan(&organizationID); errors.Is(err, sql.ErrNoRows) {
		return core.ErrNotFound
	} else if err != nil {
		return err
	}
	eligible, err := eligibleOrganizationMember(ctx, tx, organizationID, userID)
	if err != nil {
		return err
	}
	if !eligible {
		return core.ErrForbidden
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_members (project_id, user_id, role, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, user_id) DO UPDATE SET role = excluded.role`, projectID, userID, role, s.now().Unix()); err != nil {
		return classify(err)
	}
	return tx.Commit()
}

func (s *Store) UpdateProject(ctx context.Context, projectID, name, description string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE projects SET name = ?, slug = ?, description = ? WHERE id = ?`,
		strings.TrimSpace(name), core.Slugify(name), strings.TrimSpace(description), projectID)
	if err != nil {
		return classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) ListWorkItems(ctx context.Context, projectID string) ([]core.WorkItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project_id, number, title, description, status, priority,
		assignee_id, creator_id, created_at, updated_at
		FROM work_items WHERE project_id = ? ORDER BY number DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []core.WorkItem
	for rows.Next() {
		item, err := scanWorkItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) CreateWorkItem(ctx context.Context, projectID, creatorID, title, description string, status core.WorkItemStatus, priority core.WorkItemPriority, assigneeID string) (core.WorkItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkItem{}, err
	}
	defer tx.Rollback()
	assignee, err := projectAssignee(ctx, tx, projectID, assigneeID)
	if err != nil {
		return core.WorkItem{}, err
	}
	now := s.now().UTC()
	id := uuid.NewString()
	_, err = tx.ExecContext(ctx, `INSERT INTO work_items
		(id, project_id, number, title, description, status, priority, assignee_id, creator_id, created_at, updated_at)
		SELECT ?, ?, next_issue_number, ?, ?, ?, ?, ?, ?, ?, ?
		FROM projects WHERE id = ?`,
		id, projectID, strings.TrimSpace(title), strings.TrimSpace(description), status, priority, assignee, creatorID, now.Unix(), now.Unix(), projectID)
	if err != nil {
		return core.WorkItem{}, classify(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_activity (id, work_item_id, actor_id, action, detail, created_at)
		VALUES (?, ?, ?, 'created', 'Created the issue', ?)`, "created-"+strings.ReplaceAll(id, "-", ""), id, creatorID, now.Unix()); err != nil {
		return core.WorkItem{}, err
	}
	item, err := workItemByID(ctx, tx, projectID, id)
	if err != nil {
		return core.WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return core.WorkItem{}, err
	}
	return item, nil
}

func (s *Store) UpdateWorkItem(ctx context.Context, projectID, itemID, actorID, title, description string, status core.WorkItemStatus, priority core.WorkItemPriority, assigneeID string) (core.WorkItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.WorkItem{}, err
	}
	defer tx.Rollback()
	previous, err := workItemByID(ctx, tx, projectID, itemID)
	if err != nil {
		return core.WorkItem{}, err
	}
	assignee, err := projectAssignee(ctx, tx, projectID, assigneeID)
	if err != nil {
		return core.WorkItem{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE work_items SET title = ?, description = ?, status = ?, priority = ?, assignee_id = ?, updated_at = ?
		WHERE id = ? AND project_id = ?`, strings.TrimSpace(title), strings.TrimSpace(description), status, priority, assignee, s.now().Unix(), itemID, projectID)
	if err != nil {
		return core.WorkItem{}, classify(err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.WorkItem{}, core.ErrNotFound
	}
	item, err := workItemByID(ctx, tx, projectID, itemID)
	if err != nil {
		return core.WorkItem{}, err
	}
	if detail := describeWorkItemChange(previous, item); detail != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_item_activity (id, work_item_id, actor_id, action, detail, created_at)
			VALUES (?, ?, ?, 'updated', ?, ?)`, uuid.NewString(), itemID, actorID, detail, item.UpdatedAt.Unix()); err != nil {
			return core.WorkItem{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return core.WorkItem{}, err
	}
	return item, nil
}

func (s *Store) ListWorkItemActivity(ctx context.Context, projectID, itemID string) ([]core.WorkItemActivity, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM work_items WHERE project_id = ? AND id = ?)`, projectID, itemID).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, core.ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id, a.work_item_id, a.action, a.detail, a.created_at, `+historicalUserColumns+`
		FROM work_item_activity a LEFT JOIN users u ON u.id = a.actor_id
		WHERE a.work_item_id = ? ORDER BY a.created_at DESC, a.id DESC`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var activity []core.WorkItemActivity
	for rows.Next() {
		var event core.WorkItemActivity
		var eventCreated, userCreated int64
		var disabled int
		if err := rows.Scan(&event.ID, &event.WorkItemID, &event.Action, &event.Detail, &eventCreated,
			&event.Actor.ID, &event.Actor.Email, &event.Actor.DisplayName, &event.Actor.Role, &disabled, &userCreated); err != nil {
			return nil, err
		}
		event.Actor.Disabled = disabled != 0
		event.Actor.CreatedAt = time.Unix(userCreated, 0).UTC()
		event.CreatedAt = time.Unix(eventCreated, 0).UTC()
		activity = append(activity, event)
	}
	return activity, rows.Err()
}

func (s *Store) RemoveProjectMember(ctx context.Context, projectID, userID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM project_members WHERE project_id = ? AND user_id = ? AND role != 'owner'`, projectID, userID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	if err := clearIneligibleAssignments(ctx, tx, userID, projectID, s.now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateDeviceAuthorization(ctx context.Context, codeHash, userCode, clientName string, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO device_codes (device_code_hash, user_code, client_name, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		codeHash, userCode, clientName, expiresAt.Unix(), s.now().Unix())
	return classify(err)
}

func (s *Store) ApproveDeviceAuthorization(ctx context.Context, userCode, userID string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE device_codes SET approved_by = ? WHERE user_code = ? AND approved_by IS NULL AND consumed_at IS NULL AND expires_at > ?`,
		userID, userCode, s.now().Unix())
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return core.ErrNotFound
	}
	return nil
}

func (s *Store) ConsumeDeviceAuthorization(ctx context.Context, codeHash string) (DeviceAuthorization, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DeviceAuthorization{}, err
	}
	defer tx.Rollback()
	var result DeviceAuthorization
	var approvedBy sql.NullString
	var consumed sql.NullInt64
	var expires int64
	if err := tx.QueryRowContext(ctx, `SELECT user_code, approved_by, consumed_at, expires_at FROM device_codes WHERE device_code_hash = ?`, codeHash).
		Scan(&result.UserCode, &approvedBy, &consumed, &expires); errors.Is(err, sql.ErrNoRows) {
		return DeviceAuthorization{}, core.ErrNotFound
	} else if err != nil {
		return DeviceAuthorization{}, err
	}
	result.ExpiresAt = time.Unix(expires, 0).UTC()
	result.Approved = approvedBy.Valid
	result.Consumed = consumed.Valid
	result.UserID = approvedBy.String
	if result.Approved && !result.Consumed && s.now().Before(result.ExpiresAt) {
		if _, err := tx.ExecContext(ctx, `UPDATE device_codes SET consumed_at = ? WHERE device_code_hash = ?`, s.now().Unix(), codeHash); err != nil {
			return DeviceAuthorization{}, err
		}
		result.Consumed = true
		result.Granted = true
	}
	if err := tx.Commit(); err != nil {
		return DeviceAuthorization{}, err
	}
	return result, nil
}

type scanner interface{ Scan(...any) error }

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func effectiveOrganizationMember(ctx context.Context, queryer queryRower, organizationID, userID string) (bool, error) {
	var member int
	err := queryer.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM organization_members WHERE organization_id = ? AND user_id = ?
		UNION ALL
		SELECT 1 FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE t.organization_id = ? AND tm.user_id = ?
	)`, organizationID, userID, organizationID, userID).Scan(&member)
	return member != 0, err
}

func eligibleOrganizationMember(ctx context.Context, queryer queryRower, organizationID, userID string) (bool, error) {
	var eligible int
	err := queryer.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM users u WHERE u.id = ? AND u.disabled = 0 AND (
			EXISTS (SELECT 1 FROM organization_members om WHERE om.organization_id = ? AND om.user_id = u.id)
			OR EXISTS (SELECT 1 FROM teams t JOIN team_members tm ON tm.team_id = t.id WHERE t.organization_id = ? AND tm.user_id = u.id)
		)
	)`, userID, organizationID, organizationID).Scan(&eligible)
	return eligible != 0, err
}

func scanUser(row scanner) (core.User, error) {
	var user core.User
	var disabled int
	var created int64
	err := row.Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role, &disabled, &created)
	user.Disabled = disabled != 0
	user.CreatedAt = time.Unix(created, 0).UTC()
	return user, err
}

func scanProject(row scanner) (core.Project, error) {
	var project core.Project
	var created int64
	err := row.Scan(&project.ID, &project.OrganizationID, &project.Name, &project.Slug, &project.Description, &project.OwnerID, &project.CurrentRole, &created)
	project.CreatedAt = time.Unix(created, 0).UTC()
	return project, err
}

func scanWorkItem(row scanner) (core.WorkItem, error) {
	var item core.WorkItem
	var assignee, creator sql.NullString
	var created, updated int64
	err := row.Scan(&item.ID, &item.ProjectID, &item.Number, &item.Title, &item.Description, &item.Status, &item.Priority,
		&assignee, &creator, &created, &updated)
	item.AssigneeID = assignee.String
	item.CreatorID = creator.String
	item.CreatedAt = time.Unix(created, 0).UTC()
	item.UpdatedAt = time.Unix(updated, 0).UTC()
	return item, err
}

func workItemByID(ctx context.Context, queryer queryRower, projectID, itemID string) (core.WorkItem, error) {
	item, err := scanWorkItem(queryer.QueryRowContext(ctx, `SELECT id, project_id, number, title, description, status, priority,
		assignee_id, creator_id, created_at, updated_at FROM work_items WHERE project_id = ? AND id = ?`, projectID, itemID))
	if errors.Is(err, sql.ErrNoRows) {
		return core.WorkItem{}, core.ErrNotFound
	}
	return item, err
}

func describeWorkItemChange(previous, current core.WorkItem) string {
	var changes []string
	if previous.Title != current.Title {
		changes = append(changes, "Changed the title")
	}
	if previous.Description != current.Description {
		changes = append(changes, "Updated the description")
	}
	if previous.Status != current.Status {
		changes = append(changes, fmt.Sprintf("Changed status from %s to %s", previous.Status, current.Status))
	}
	if previous.Priority != current.Priority {
		changes = append(changes, fmt.Sprintf("Changed priority from %s to %s", previous.Priority, current.Priority))
	}
	if previous.AssigneeID != current.AssigneeID {
		switch {
		case current.AssigneeID == "":
			changes = append(changes, "Cleared the assignee")
		case previous.AssigneeID == "":
			changes = append(changes, "Assigned the issue")
		default:
			changes = append(changes, "Changed the assignee")
		}
	}
	return strings.Join(changes, "; ")
}

func projectAssignee(ctx context.Context, queryer queryRower, projectID, assigneeID string) (any, error) {
	if strings.TrimSpace(assigneeID) == "" {
		return nil, nil
	}
	var eligible int
	err := queryer.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM project_user_access pm JOIN users u ON u.id = pm.user_id
		WHERE pm.project_id = ? AND pm.user_id = ? AND u.disabled = 0
	)`, projectID, assigneeID).Scan(&eligible)
	if err != nil {
		return nil, err
	}
	if eligible == 0 {
		return nil, core.ErrInvalidAssignee
	}
	return assigneeID, nil
}

func scanProjectMembers(rows *sql.Rows) ([]core.ProjectMember, error) {
	var members []core.ProjectMember
	for rows.Next() {
		var member core.ProjectMember
		var disabled int
		var userCreated, memberCreated int64
		if err := rows.Scan(&member.User.ID, &member.User.Email, &member.User.DisplayName, &member.User.Role, &disabled, &userCreated, &member.ProjectRole, &memberCreated); err != nil {
			return nil, err
		}
		member.User.Disabled = disabled != 0
		member.User.CreatedAt = time.Unix(userCreated, 0).UTC()
		member.CreatedAt = time.Unix(memberCreated, 0).UTC()
		members = append(members, member)
	}
	return members, rows.Err()
}

func clearIneligibleAssignments(ctx context.Context, tx *sql.Tx, userID, projectID string, now int64) error {
	query := `UPDATE work_items SET assignee_id = NULL, updated_at = ?, version = version + 1
		WHERE assignee_id IS NOT NULL
		AND (? = '' OR assignee_id = ?)
		AND (? = '' OR project_id = ?)
		AND NOT EXISTS (
			SELECT 1 FROM project_user_access access
			JOIN users ON users.id = access.user_id
			WHERE access.project_id = work_items.project_id
			AND access.user_id = work_items.assignee_id
			AND users.disabled = 0
		)`
	_, err := tx.ExecContext(ctx, query, now, userID, userID, projectID, projectID)
	return err
}

func newUser(displayName, email string, role core.Role, now time.Time) core.User {
	return core.User{ID: uuid.NewString(), Email: normalizeEmail(email), DisplayName: strings.TrimSpace(displayName), Role: role, CreatedAt: now.UTC()}
}

func normalizeEmail(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func classify(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "unique constraint") || strings.Contains(message, "foreign key constraint") {
		return fmt.Errorf("%w: %v", core.ErrConflict, err)
	}
	return err
}
