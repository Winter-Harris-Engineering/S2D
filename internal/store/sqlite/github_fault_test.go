package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"s2d/internal/core"
)

func TestGitHubReadDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, query string
		call        func(*Store) error
	}{
		{"configuration", "SELECT enabled, mode", func(s *Store) error { _, err := s.GitHubConfiguration(ctx); return err }},
		{"flow", "DELETE FROM github_flows.*RETURNING", func(s *Store) error { _, err := s.ConsumeGitHubFlow(ctx, "state"); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, mock := faultStore(t)
			mock.ExpectQuery(tc.query).WillReturnError(databaseFault)
			if err := tc.call(s); !errors.Is(err, databaseFault) {
				t.Fatalf("query error: %v", err)
			}
			mock.ExpectQuery(tc.query).WillReturnRows(oneColumn())
			if err := tc.call(s); err == nil {
				t.Fatal("scan failure ignored")
			}
		})
	}
}

func TestGitHubSaveDatabaseFaults(t *testing.T) {
	cfg := githubConfigFixture()
	for _, stage := range []string{"begin", "save", "invalidate", "commit"} {
		t.Run(stage, func(t *testing.T) {
			s, mock := faultStore(t)
			begin := mock.ExpectBegin()
			if stage == "begin" {
				begin.WillReturnError(databaseFault)
			} else {
				save := mock.ExpectExec("INSERT INTO github_configuration").WithArgs(cfg.Enabled, cfg.Mode, cfg.EnterpriseURL, cfg.ClientID, cfg.Secret, cfg.Revision)
				if stage == "save" {
					save.WillReturnError(databaseFault)
				} else {
					save.WillReturnResult(sqlmock.NewResult(1, 1))
					invalidate := mock.ExpectExec("DELETE FROM github_flows")
					if stage == "invalidate" {
						invalidate.WillReturnError(databaseFault)
					} else {
						invalidate.WillReturnResult(sqlmock.NewResult(0, 0))
						mock.ExpectCommit().WillReturnError(databaseFault)
					}
				}
				if stage != "commit" {
					mock.ExpectRollback()
				}
			}
			if err := s.SaveGitHubConfiguration(context.Background(), cfg); !errors.Is(err, databaseFault) {
				t.Fatalf("save error: %v", err)
			}
		})
	}
}

func TestGitHubCreateFlowDatabaseFaults(t *testing.T) {
	s, mock := faultStore(t)
	mock.ExpectExec("DELETE FROM github_flows WHERE expires_at <=").WithArgs(s.now().Unix()).WillReturnError(databaseFault)
	if err := s.CreateGitHubFlow(context.Background(), core.SSOFlow{}); !errors.Is(err, databaseFault) {
		t.Fatalf("prune error: %v", err)
	}
}

func TestGitHubResolveDatabaseFaults(t *testing.T) {
	ctx := context.Background()
	identity := core.SSOIdentity{Issuer: "https://github.com", Subject: "42", Name: "GitHub User", Email: "user@example.test"}
	for _, stage := range []string{"begin", "configuration", "identity", "insert user", "load missing", "load user", "disabled", "session", "update user", "insert identity", "commit"} {
		t.Run(stage, func(t *testing.T) {
			s, mock := faultStore(t)
			begin := mock.ExpectBegin()
			if stage == "begin" {
				begin.WillReturnError(databaseFault)
			} else {
				cfg := mock.ExpectQuery("SELECT EXISTS.*github_configuration").WithArgs("github-revision")
				if stage == "configuration" {
					cfg.WillReturnError(databaseFault)
				} else {
					cfg.WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
					lookup := mock.ExpectQuery("SELECT user_id FROM github_identities").WithArgs(identity.Issuer, identity.Subject)
					if stage == "identity" {
						lookup.WillReturnError(databaseFault)
					} else if stage == "load missing" || stage == "load user" || stage == "disabled" || stage == "session" || stage == "update user" {
						lookup.WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow("local-user"))
						user := mock.ExpectQuery("SELECT id, email, display_name, role, disabled, created_at FROM users").WithArgs("local-user")
						if stage == "load missing" {
							user.WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}))
						} else if stage == "load user" {
							user.WillReturnError(databaseFault)
						} else {
							disabled := 0
							if stage == "disabled" {
								disabled = 1
							}
							user.WillReturnRows(sqlmock.NewRows([]string{"id", "email", "display_name", "role", "disabled", "created_at"}).AddRow("local-user", "user@example.test", "Local User", "admin", disabled, 10))
							if stage == "session" {
								mock.ExpectQuery("SELECT EXISTS.*sessions").WithArgs("session", "local-user", s.now().Unix()).WillReturnError(databaseFault)
							} else if stage == "update user" {
								mock.ExpectExec("UPDATE users SET display_name").WithArgs(identity.Name, identity.Email, "local-user").WillReturnError(databaseFault)
							}
						}
					} else {
						lookup.WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
						insert := mock.ExpectExec("INSERT INTO users").WithArgs(sqlmock.AnyArg(), identity.Email, identity.Name, core.RoleUser, s.now().Unix())
						if stage == "insert user" {
							insert.WillReturnError(databaseFault)
						} else {
							insert.WillReturnResult(sqlmock.NewResult(1, 1))
							binding := mock.ExpectExec("INSERT INTO github_identities").WithArgs(identity.Issuer, identity.Subject, sqlmock.AnyArg())
							if stage == "insert identity" {
								binding.WillReturnError(databaseFault)
							} else {
								binding.WillReturnResult(sqlmock.NewResult(1, 1))
								mock.ExpectCommit().WillReturnError(databaseFault)
							}
						}
					}
				}
				if stage != "commit" {
					mock.ExpectRollback()
				}
			}
			linkUser, session := "", ""
			if stage == "session" {
				linkUser, session = "local-user", "session"
			}
			if _, err := s.ResolveGitHubIdentity(ctx, identity, linkUser, "github-revision", session); err == nil || (stage == "session" || stage == "update user") && !errors.Is(err, databaseFault) {
				t.Fatalf("fault did not reach %s: %v", stage, err)
			}
		})
	}
}
