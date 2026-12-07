package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

func TestSSOReadDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name  string
		query string
		call  func(*Store) error
	}{
		{"configuration", "SELECT enabled, tenant_id", func(store *Store) error { _, err := store.SSOConfiguration(ctx); return err }},
		{"identity presence", "SELECT EXISTS", func(store *Store) error { _, err := store.HasSSOIdentity(ctx, "user"); return err }},
		{"flow consumption", "DELETE FROM sso_flows.*RETURNING", func(store *Store) error { _, err := store.ConsumeSSOFlow(ctx, "state"); return err }},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, mock := faultStore(t)
			mock.ExpectQuery(test.query).WillReturnError(databaseFault)
			if err := test.call(store); !errors.Is(err, databaseFault) {
				t.Fatalf("database error = %v, want injected fault", err)
			}
			mock.ExpectQuery(test.query).WillReturnRows(oneColumn())
			if err := test.call(store); err == nil {
				t.Fatal("scan failure was ignored")
			}
		})
	}
}

func TestSaveSSOConfigurationDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	cfg := ssoConfigurationFixture()
	for _, stage := range []string{"begin", "save", "invalidate", "commit"} {
		t.Run(stage, func(t *testing.T) {
			store, mock := faultStore(t)
			begin := mock.ExpectBegin()
			if stage == "begin" {
				begin.WillReturnError(databaseFault)
			} else {
				save := mock.ExpectExec("INSERT INTO sso_configuration").WithArgs(cfg.Enabled, cfg.TenantID, cfg.ClientID, cfg.Secret, cfg.Revision, cfg.Cloud)
				if stage == "save" {
					save.WillReturnError(databaseFault)
				} else {
					save.WillReturnResult(sqlmock.NewResult(1, 1))
					invalidate := mock.ExpectExec("DELETE FROM sso_flows").WithArgs()
					if stage == "invalidate" {
						invalidate.WillReturnError(databaseFault)
					} else {
						invalidate.WillReturnResult(sqlmock.NewResult(0, 2))
						mock.ExpectCommit().WillReturnError(databaseFault)
					}
				}
				if stage != "commit" {
					mock.ExpectRollback()
				}
			}
			if err := store.SaveSSOConfiguration(ctx, cfg); !errors.Is(err, databaseFault) {
				t.Fatalf("save error = %v, want injected fault", err)
			}
		})
	}
}

func TestCreateSSOFlowDatabaseFaults(t *testing.T) {
	for _, stage := range []string{"prune", "insert"} {
		t.Run(stage, func(t *testing.T) {
			store, mock := faultStore(t)
			flow := ssoFlowFixture(store, "state-hash")
			flow.LinkUserID, flow.SessionHash = "link-user", "session-hash"
			prune := mock.ExpectExec("DELETE FROM sso_flows WHERE expires_at <=").WithArgs(store.now().Unix())
			if stage == "prune" {
				prune.WillReturnError(databaseFault)
			} else {
				prune.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO sso_flows").WithArgs(flow.StateHash, flow.Nonce, flow.Verifier, flow.ReturnTo, flow.LinkUserID, flow.SessionHash, flow.Revision, flow.ExpiresAt.Unix()).WillReturnError(databaseFault)
			}
			if err := store.CreateSSOFlow(context.Background(), flow); !errors.Is(err, databaseFault) {
				t.Fatalf("create error = %v, want injected fault", err)
			}
		})
	}
}

func TestResolveSSOIdentityDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	identity := ssoIdentityFixture()
	for _, stage := range []string{"begin", "configuration", "identity", "insert user", "load user", "update user", "insert identity", "commit"} {
		t.Run(stage, func(t *testing.T) {
			store, mock := faultStore(t)
			prepare := func() {
				if stage == "begin" {
					mock.ExpectBegin().WillReturnError(databaseFault)
					return
				}
				mock.ExpectBegin()
				cfg := mock.ExpectQuery("SELECT EXISTS.*sso_configuration").WithArgs("revision-1")
				if stage == "configuration" {
					cfg.WillReturnError(databaseFault)
					return
				}
				cfg.WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
				lookup := mock.ExpectQuery("SELECT user_id FROM sso_identities").WithArgs(identity.Issuer, identity.Subject)
				if stage == "identity" {
					lookup.WillReturnError(databaseFault)
					return
				}
				if stage == "load user" || stage == "update user" {
					lookup.WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow("local-user"))
					user := mock.ExpectQuery("SELECT id, email, display_name, role, disabled, created_at FROM users").WithArgs("local-user")
					if stage == "load user" {
						user.WillReturnError(databaseFault)
						return
					}
					user.WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}).AddRow("local-user", "local@example.com", "Local", "admin", 0, 10))
					mock.ExpectExec("UPDATE users SET display_name").WithArgs("Entra User", "entra@example.com", "local-user").WillReturnError(databaseFault)
					return
				}
				lookup.WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
				user := mock.ExpectExec("INSERT INTO users").WithArgs(sqlmock.AnyArg(), "entra@example.com", "Entra User", core.RoleUser, store.now().Unix())
				if stage == "insert user" {
					user.WillReturnError(databaseFault)
					return
				}
				user.WillReturnResult(sqlmock.NewResult(1, 1))
				binding := mock.ExpectExec("INSERT INTO sso_identities").WithArgs(identity.Issuer, identity.Subject, sqlmock.AnyArg())
				if stage == "insert identity" {
					binding.WillReturnError(databaseFault)
					return
				}
				binding.WillReturnResult(sqlmock.NewResult(1, 1))
				mock.ExpectCommit().WillReturnError(databaseFault)
			}
			prepare()
			if stage != "begin" && stage != "commit" {
				mock.ExpectRollback()
			}
			if user, err := store.ResolveSSOIdentity(ctx, identity, "", "revision-1", ""); !errors.Is(err, databaseFault) || user != (core.User{}) {
				t.Fatalf("resolve user = %+v, error = %v, want zero user and injected fault", user, err)
			}
		})
	}
}
