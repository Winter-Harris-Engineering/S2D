package sqlite

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"s2d/internal/core"
)

func TestSSOLinkRequiresLiveInitiatingBrowserSession(t *testing.T) {
	ctx := context.Background()
	for _, linked := range []bool{false, true} {
		for _, scenario := range []string{"empty hash", "wrong hash", "other user", "cli session", "expired", "expiry boundary", "revoked", "password reset", "disabled", "disabled then reenabled"} {
			t.Run(fmt.Sprintf("linked=%t/%s", linked, scenario), func(t *testing.T) {
				store := ssoTestStore(t)
				local, err := store.CreateUser(ctx, "Local account", "local@example.com", "local-hash", core.RoleUser)
				if err != nil {
					t.Fatal(err)
				}
				other, err := store.CreateUser(ctx, "Other account", "other@example.com", "other-hash", core.RoleUser)
				if err != nil {
					t.Fatal(err)
				}
				hash := "initiating-session"
				expires := store.now().Add(time.Hour)
				if err := store.CreateSession(ctx, hash, local.ID, "browser", expires); err != nil {
					t.Fatal(err)
				}
				identity := ssoIdentityFixture()
				wantIdentities := 0
				if linked {
					local, err = store.ResolveSSOIdentity(ctx, identity, local.ID, "revision-1", hash)
					if err != nil {
						t.Fatal(err)
					}
					wantIdentities = 1
				}
				wantPassword, wantError := "local-hash", core.ErrUnauthorized
				wantSessions := 1
				switch scenario {
				case "empty hash":
					hash = ""
				case "wrong hash":
					hash = "another-session"
				case "other user", "cli session", "expired", "expiry boundary":
					if err := store.DeleteSession(ctx, hash); err != nil {
						t.Fatal(err)
					}
					owner, kind := local.ID, "browser"
					switch scenario {
					case "other user":
						owner = other.ID
					case "cli session":
						kind = "cli"
					case "expired":
						expires = store.now().Add(-time.Second)
					case "expiry boundary":
						expires = store.now()
					}
					if err := store.CreateSession(ctx, hash, owner, kind, expires); err != nil {
						t.Fatal(err)
					}
				case "revoked":
					if err := store.DeleteSession(ctx, hash); err != nil {
						t.Fatal(err)
					}
					wantSessions = 0
				case "password reset":
					wantPassword = "replacement-hash"
					if err := store.ResetUserPassword(ctx, local.ID, wantPassword); err != nil {
						t.Fatal(err)
					}
					wantSessions = 0
				case "disabled", "disabled then reenabled":
					if local, err = store.UpdateUser(ctx, local.ID, core.RoleUser, true); err != nil {
						t.Fatal(err)
					}
					if scenario == "disabled then reenabled" {
						if local, err = store.UpdateUser(ctx, local.ID, core.RoleUser, false); err != nil {
							t.Fatal(err)
						}
					} else {
						wantError = core.ErrForbidden
					}
					wantSessions = 0
				}
				identity.Name, identity.Email = "Rejected profile update", "rejected@example.com"
				got, err := store.ResolveSSOIdentity(ctx, identity, local.ID, "revision-1", hash)
				if !errors.Is(err, wantError) || got != (core.User{}) {
					t.Fatalf("invalid initiating session: user=%+v err=%v, want %v", got, err, wantError)
				}
				assertSSOAccount(t, store, local, wantPassword)
				assertSSOAccount(t, store, other, "other-hash")
				assertSSOCount(t, store, "SELECT COUNT(*) FROM users", 2)
				assertSSOCount(t, store, "SELECT COUNT(*) FROM sso_identities", wantIdentities)
				assertSSOCount(t, store, "SELECT COUNT(*) FROM sessions", wantSessions)
			})
		}
	}
}

func TestSSOLinkSessionQueryFaultRollsBack(t *testing.T) {
	ctx := context.Background()
	for _, scanFailure := range []bool{false, true} {
		t.Run(fmt.Sprintf("scan=%t", scanFailure), func(t *testing.T) {
			store, mock := faultStore(t)
			identity := ssoIdentityFixture()
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT EXISTS.*sso_configuration").WithArgs("revision-1").WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
			mock.ExpectQuery("SELECT user_id FROM sso_identities").WithArgs(identity.Issuer, identity.Subject).WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			mock.ExpectQuery("SELECT id, email, display_name, role, disabled, created_at FROM users").WithArgs("local-user").WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}).AddRow("local-user", "local@example.com", "Local", "user", 0, 10))
			query := mock.ExpectQuery("SELECT EXISTS.*FROM sessions.*kind = 'browser'.*expires_at >").WithArgs("initiating-session", "local-user", store.now().Unix())
			if scanFailure {
				query.WillReturnRows(oneColumn())
			} else {
				query.WillReturnError(databaseFault)
			}
			mock.ExpectRollback()
			user, err := store.ResolveSSOIdentity(ctx, identity, "local-user", "revision-1", "initiating-session")
			if err == nil || user != (core.User{}) || (!scanFailure && !errors.Is(err, databaseFault)) {
				t.Fatalf("session validation fault: user=%+v err=%v", user, err)
			}
		})
	}
}
