package sqlite

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

func ssoConfigurationFixture() core.SSOConfiguration {
	return core.SSOConfiguration{Cloud: core.AzurePublic, Enabled: true, TenantID: "tenant", ClientID: "client", Secret: []byte{0, 1, 255, 2}, Revision: "revision-1"}
}

func ssoIdentityFixture() core.SSOIdentity {
	return core.SSOIdentity{Issuer: "https://login.microsoftonline.com/tenant/v2.0", Subject: "subject", Name: "  Entra User  ", Email: "  ENTRA@example.com  "}
}

func ssoFlowFixture(store *Store, state string) core.SSOFlow {
	return core.SSOFlow{StateHash: state, Nonce: "nonce-" + state, Verifier: "verifier-" + state, ReturnTo: "/projects", Revision: "revision-1", ExpiresAt: store.now().Add(time.Minute)}
}

func ssoTestStore(t *testing.T) *Store {
	t.Helper()
	store := testStore(t)
	store.now = func() time.Time { return time.Unix(1800000000, 0).UTC() }
	if err := store.SaveSSOConfiguration(context.Background(), ssoConfigurationFixture()); err != nil {
		t.Fatal(err)
	}
	return store
}

func assertSSOCount(t *testing.T, store *Store, query string, want int, args ...any) {
	t.Helper()
	var got int
	if err := store.db.QueryRowContext(context.Background(), query, args...).Scan(&got); err != nil || got != want {
		t.Fatalf("%s: count = %d, want %d, err = %v", query, got, want, err)
	}
}

func assertSSOAccount(t *testing.T, store *Store, want core.User, passwordHash string) {
	t.Helper()
	got, err := store.AuthUserByID(context.Background(), want.ID)
	if err != nil || got.User != want || got.PasswordHash != passwordHash {
		t.Fatalf("account = %+v, want %+v with preserved password, err = %v", got, want, err)
	}
}

func TestSSOJITIdentityLifecycle(t *testing.T) {
	ctx := context.Background()
	store := ssoTestStore(t)
	admin, err := store.BootstrapAdmin(ctx, "Administrator", "admin@example.com", "local-hash")
	if err != nil {
		t.Fatal(err)
	}
	org, err := store.CreateOrganization(ctx, "Engineering")
	if err != nil {
		t.Fatal(err)
	}
	team, err := store.CreateTeam(ctx, org.ID, "Platform")
	if err != nil {
		t.Fatal(err)
	}
	project, err := store.CreateProject(ctx, admin.ID, org.ID, true, "Existing project", "Retain access boundaries")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	identity := ssoIdentityFixture()
	user, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session")
	if err != nil || user.ID == "" || user.Role != core.RoleUser || user.Disabled || user.DisplayName != "Entra User" || user.Email != "entra@example.com" || !user.CreatedAt.Equal(store.now()) {
		t.Fatalf("JIT user = %+v, err = %v", user, err)
	}
	assertSSOAccount(t, store, user, "")
	for _, table := range []string{"organization_members", "team_members", "project_members", "project_user_access"} {
		assertSSOCount(t, store, "SELECT COUNT(*) FROM "+table+" WHERE user_id = ?", 0, user.ID)
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM projects WHERE owner_id = ?", 0, user.ID)
	if projects, err := store.ListProjects(ctx, user.ID, false); err != nil || len(projects) != 0 {
		t.Fatalf("JIT project access = %+v, err = %v", projects, err)
	}
	if linked, err := store.HasSSOIdentity(ctx, user.ID); err != nil || !linked {
		t.Fatalf("JIT identity = %v, err = %v", linked, err)
	}
	if linked, err := store.HasSSOIdentity(ctx, admin.ID); err != nil || linked {
		t.Fatalf("local identity = %v, err = %v", linked, err)
	}

	// Neither profile edits nor a later login create a new local account.
	identity.Name, identity.Email = "  Renamed User  ", " RENAMED@example.com "
	updated, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session")
	if err != nil || updated.ID != user.ID || updated.DisplayName != "Renamed User" || updated.Email != "renamed@example.com" || updated.CreatedAt != user.CreatedAt || updated.Role != core.RoleUser {
		t.Fatalf("stable identity = %+v, err = %v", updated, err)
	}
	assertSSOAccount(t, store, updated, "")
	assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 2)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 1)
	for _, other := range []core.SSOIdentity{
		{Issuer: identity.Issuer + "/other", Subject: identity.Subject, Name: "Other issuer", Email: "issuer@example.com"},
		{Issuer: identity.Issuer, Subject: identity.Subject + "-other", Name: "Other subject", Email: "subject@example.com"},
	} {
		got, err := store.ResolveSSOIdentity(ctx, other, "", "revision-1", "local-session")
		if err != nil || got.ID == updated.ID || got.Role != core.RoleUser {
			t.Fatalf("distinct issuer/subject = %+v, err = %v", got, err)
		}
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 4)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 3)
	assertSSOAccount(t, store, admin, "local-hash")
}

func TestSSOEmailCollisionsNeverAutoLink(t *testing.T) {
	ctx := context.Background()
	store := ssoTestStore(t)
	local, err := store.CreateUser(ctx, "Local administrator", "local@example.com", "local-hash", core.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	identity := ssoIdentityFixture()
	identity.Email = " LOCAL@example.com "
	if _, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("email collision = %v", err)
	}
	assertSSOAccount(t, store, local, "local-hash")
	assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 1)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 0)

	identity.Email = "entra@example.com"
	user, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session")
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range []core.SSOIdentity{
		{Issuer: identity.Issuer, Subject: identity.Subject, Name: "Collision update", Email: local.Email},
		{Issuer: identity.Issuer, Subject: "unlinked-subject", Name: "Different person", Email: user.Email},
	} {
		if _, err := store.ResolveSSOIdentity(ctx, changed, "", "revision-1", "local-session"); !errors.Is(err, core.ErrConflict) {
			t.Fatalf("profile/identity collision = %v", err)
		}
		assertSSOAccount(t, store, local, "local-hash")
		assertSSOAccount(t, store, user, "")
		assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 2)
		assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 1)
	}
}

func TestSSOExplicitLinkPreservesCredentialsAndRole(t *testing.T) {
	ctx := context.Background()
	for _, role := range []core.Role{core.RoleAdmin, core.RoleUser} {
		t.Run(string(role), func(t *testing.T) {
			store := ssoTestStore(t)
			local, err := store.CreateUser(ctx, "Local User", "local@example.com", "local-hash", role)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.CreateSession(ctx, "local-session", local.ID, "browser", store.now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			identity := ssoIdentityFixture()
			for _, linkID := range []string{local.ID, local.ID, ""} {
				linked, err := store.ResolveSSOIdentity(ctx, identity, linkID, "revision-1", "local-session")
				if err != nil || linked.ID != local.ID || linked.Role != role || linked.CreatedAt != local.CreatedAt || linked.DisplayName != "Entra User" || linked.Email != "entra@example.com" {
					t.Fatalf("linked user = %+v, err = %v", linked, err)
				}
				assertSSOAccount(t, store, linked, "local-hash")
				local = linked
			}
			if got, err := store.SessionUser(ctx, "local-session"); err != nil || got.ID != local.ID {
				t.Fatalf("preserved session = %+v, err = %v", got, err)
			}
			other, err := store.CreateUser(ctx, "Other", "other@example.com", "other-hash", core.RoleUser)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.ResolveSSOIdentity(ctx, identity, other.ID, "revision-1", "local-session"); !errors.Is(err, core.ErrConflict) {
				t.Fatalf("identity reassignment = %v", err)
			}
			// The unique user binding also prevents replacing a linked identity.
			identity.Subject, identity.Name, identity.Email = "replacement", "Replaced", "replacement@example.com"
			if _, err := store.ResolveSSOIdentity(ctx, identity, local.ID, "revision-1", "local-session"); !errors.Is(err, core.ErrConflict) {
				t.Fatalf("identity replacement = %v", err)
			}
			if _, err := store.ResolveSSOIdentity(ctx, identity, "missing-user", "revision-1", "local-session"); !errors.Is(err, core.ErrNotFound) {
				t.Fatalf("link missing user = %v", err)
			}
			assertSSOAccount(t, store, local, "local-hash")
			assertSSOAccount(t, store, other, "other-hash")
			assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 2)
			assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 1)
		})
	}
}

func TestSSORejectsDisabledUsersAndChangedConfiguration(t *testing.T) {
	ctx := context.Background()
	store := ssoTestStore(t)
	identity := ssoIdentityFixture()
	user, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session")
	if err != nil {
		t.Fatal(err)
	}
	user, err = store.UpdateUser(ctx, user.ID, core.RoleUser, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, linkID := range []string{"", user.ID} {
		if _, err := store.ResolveSSOIdentity(ctx, identity, linkID, "revision-1", "local-session"); !errors.Is(err, core.ErrForbidden) {
			t.Fatalf("disabled identity = %v", err)
		}
	}
	other := identity
	other.Subject, other.Name = "other-subject", "Disabled link"
	if _, err := store.ResolveSSOIdentity(ctx, other, user.ID, "revision-1", "local-session"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("new link to disabled user = %v", err)
	}
	assertSSOAccount(t, store, user, "")
	if _, err := store.UpdateUser(ctx, user.ID, core.RoleUser, false); err != nil {
		t.Fatal(err)
	}
	if got, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", "local-session"); err != nil || got.ID != user.ID {
		t.Fatalf("reenabled identity = %+v, err = %v", got, err)
	}
	for _, state := range []string{"disabled", "changed revision", "missing"} {
		t.Run(state, func(t *testing.T) {
			cfg := ssoConfigurationFixture()
			if state == "disabled" {
				cfg.Enabled = false
			} else {
				cfg.Revision = "revision-2"
			}
			if err := store.SaveSSOConfiguration(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			if state == "missing" {
				if _, err := store.db.Exec(`DELETE FROM sso_configuration`); err != nil {
					t.Fatal(err)
				}
			}
			for _, candidate := range []core.SSOIdentity{identity, other} {
				for _, linkID := range []string{"", user.ID} {
					if _, err := store.ResolveSSOIdentity(ctx, candidate, linkID, "revision-1", "local-session"); !errors.Is(err, core.ErrForbidden) {
						t.Fatalf("invalid configuration accepted identity: %v", err)
					}
				}
			}
			assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 1)
			assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 1)
		})
	}
}

func TestSSOFlowLifecycle(t *testing.T) {
	ctx := context.Background()
	store := ssoTestStore(t)
	for _, link := range []bool{false, true} {
		flow := ssoFlowFixture(store, "state-hash")
		if link {
			flow.LinkUserID, flow.SessionHash, flow.ReturnTo = "local-user", "session-hash", "/account"
		}
		if err := store.CreateSSOFlow(ctx, flow); err != nil {
			t.Fatal(err)
		}
		if err := store.CreateSSOFlow(ctx, flow); err == nil {
			t.Fatal("duplicate state replaced a pending flow")
		}
		got, err := store.ConsumeSSOFlow(ctx, flow.StateHash)
		if err != nil || got.Nonce != flow.Nonce || got.Verifier != flow.Verifier || got.ReturnTo != flow.ReturnTo || got.LinkUserID != flow.LinkUserID || got.SessionHash != flow.SessionHash || got.Revision != flow.Revision || !got.ExpiresAt.Equal(flow.ExpiresAt) {
			t.Fatalf("consumed flow = %+v, want %+v, err = %v", got, flow, err)
		}
		if _, err := store.ConsumeSSOFlow(ctx, flow.StateHash); !errors.Is(err, core.ErrUnauthorized) {
			t.Fatalf("replayed flow = %v", err)
		}
	}
	for _, elapsed := range []time.Duration{time.Minute, time.Minute + time.Second} {
		flow := ssoFlowFixture(store, "expired-state")
		if err := store.CreateSSOFlow(ctx, flow); err != nil {
			t.Fatal(err)
		}
		now := store.now().Add(elapsed)
		store.now = func() time.Time { return now }
		for range 2 {
			if _, err := store.ConsumeSSOFlow(ctx, flow.StateHash); !errors.Is(err, core.ErrUnauthorized) {
				t.Fatalf("expired flow = %v", err)
			}
		}
		assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows", 0)
	}
	if _, err := store.ConsumeSSOFlow(ctx, "unknown-state"); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("unknown flow = %v", err)
	}

	// Creating a flow prunes expired entries, including the exact expiry boundary.
	for _, state := range []string{"old", "boundary", "live"} {
		flow := ssoFlowFixture(store, state)
		if state == "old" {
			flow.ExpiresAt = store.now().Add(time.Second)
		} else if state == "boundary" {
			flow.ExpiresAt = store.now().Add(2 * time.Second)
		}
		if err := store.CreateSSOFlow(ctx, flow); err != nil {
			t.Fatal(err)
		}
	}
	now := store.now().Add(2 * time.Second)
	store.now = func() time.Time { return now }
	if err := store.CreateSSOFlow(ctx, ssoFlowFixture(store, "new")); err != nil {
		t.Fatal(err)
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows", 2)
	for _, state := range []string{"old", "boundary"} {
		assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows WHERE state_hash = ?", 0, state)
	}
	for _, state := range []string{"live", "new"} {
		if _, err := store.ConsumeSSOFlow(ctx, state); err != nil {
			t.Fatalf("live flow %s = %v", state, err)
		}
	}
}

func TestSSOFlowConcurrentConsumption(t *testing.T) {
	store := ssoTestStore(t)
	ctx := context.Background()
	flow := ssoFlowFixture(store, "raced-state")
	if err := store.CreateSSOFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	start, results := make(chan struct{}), make(chan error, 16)
	for range cap(results) {
		go func() {
			<-start
			_, err := store.ConsumeSSOFlow(ctx, flow.StateHash)
			results <- err
		}()
	}
	close(start)
	consumed := 0
	for range cap(results) {
		if err := <-results; err == nil {
			consumed++
		} else if !errors.Is(err, core.ErrUnauthorized) {
			t.Errorf("concurrent consume = %v", err)
		}
	}
	if consumed != 1 {
		t.Fatalf("flow consumed %d times, want exactly once", consumed)
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows", 0)
}

func TestSSOConfigurationInvalidatesPendingAndConsumedFlows(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	if cfg, err := store.SSOConfiguration(ctx); err != nil || !reflect.DeepEqual(cfg, core.SSOConfiguration{Cloud: core.AzurePublic}) {
		t.Fatalf("default configuration = %+v, err = %v", cfg, err)
	}
	for _, enabled := range []bool{true, false} {
		cfg := ssoConfigurationFixture()
		if err := store.SaveSSOConfiguration(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		for _, state := range []string{"pending-login", "pending-link", "in-flight"} {
			flow := ssoFlowFixture(store, state)
			if state == "pending-link" {
				flow.LinkUserID, flow.SessionHash = "user", "session"
			}
			if err := store.CreateSSOFlow(ctx, flow); err != nil {
				t.Fatal(err)
			}
		}
		inFlight, err := store.ConsumeSSOFlow(ctx, "in-flight")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Enabled, cfg.Revision, cfg.TenantID, cfg.ClientID, cfg.Secret = enabled, "revision-2", "other-tenant", "other-client", []byte{5, 0, 255}
		if err := store.SaveSSOConfiguration(ctx, cfg); err != nil {
			t.Fatal(err)
		}
		if got, err := store.SSOConfiguration(ctx); err != nil || !reflect.DeepEqual(got, cfg) {
			t.Fatalf("saved configuration = %+v, want %+v, err = %v", got, cfg, err)
		}
		assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows", 0)
		for _, state := range []string{"pending-login", "pending-link", "in-flight"} {
			if _, err := store.ConsumeSSOFlow(ctx, state); !errors.Is(err, core.ErrUnauthorized) {
				t.Fatalf("invalidated flow = %v", err)
			}
		}
		if _, err := store.ResolveSSOIdentity(ctx, ssoIdentityFixture(), "", inFlight.Revision, ""); !errors.Is(err, core.ErrForbidden) {
			t.Fatalf("in-flight old revision = %v", err)
		}
		assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 0)
	}
}

func TestSSOWritesRollbackOnDatabaseFailure(t *testing.T) {
	ctx := context.Background()
	t.Run("configuration and pending flows", func(t *testing.T) {
		store := ssoTestStore(t)
		flow := ssoFlowFixture(store, "pending")
		if err := store.CreateSSOFlow(ctx, flow); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec(`CREATE TRIGGER fail_flow_delete BEFORE DELETE ON sso_flows BEGIN SELECT RAISE(ABORT, 'injected flow deletion failure'); END`); err != nil {
			t.Fatal(err)
		}
		cfg := ssoConfigurationFixture()
		cfg.Enabled, cfg.Revision = false, "revision-2"
		if err := store.SaveSSOConfiguration(ctx, cfg); err == nil || !strings.Contains(err.Error(), "injected flow deletion failure") {
			t.Fatalf("configuration fault = %v", err)
		}
		if got, err := store.SSOConfiguration(ctx); err != nil || !reflect.DeepEqual(got, ssoConfigurationFixture()) {
			t.Fatalf("configuration rollback = %+v, err = %v", got, err)
		}
		assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_flows", 1)
		if _, err := store.db.Exec(`DROP TRIGGER fail_flow_delete`); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ConsumeSSOFlow(ctx, flow.StateHash); err != nil {
			t.Fatalf("pending flow after rollback = %v", err)
		}
	})
	for _, link := range []bool{false, true} {
		name := "JIT user"
		if link {
			name = "linked profile"
		}
		t.Run(name, func(t *testing.T) {
			store := ssoTestStore(t)
			local, err := store.CreateUser(ctx, "Local", "local@example.com", "local-hash", core.RoleUser)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.Exec(`CREATE TRIGGER fail_identity_insert BEFORE INSERT ON sso_identities BEGIN SELECT RAISE(ABORT, 'injected identity insertion failure'); END`); err != nil {
				t.Fatal(err)
			}
			linkID := ""
			if link {
				linkID = local.ID
				if err := store.CreateSession(ctx, "local-session", local.ID, "browser", store.now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := store.ResolveSSOIdentity(ctx, ssoIdentityFixture(), linkID, "revision-1", "local-session"); err == nil || !strings.Contains(err.Error(), "injected identity insertion failure") {
				t.Fatalf("identity fault = %v", err)
			}
			assertSSOAccount(t, store, local, "local-hash")
			assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 1)
			assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", 0)
		})
	}
}
