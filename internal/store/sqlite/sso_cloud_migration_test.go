package sqlite

import (
	"bytes"
	"context"
	"reflect"
	"testing"
	"time"

	"s2d/internal/auth"
	"s2d/internal/core"
)

func TestMigration9PreservesPublicSSOCredentialsAndIdentities(t *testing.T) {
	store, path := schema7Store(t)
	ctx := context.Background()
	if _, err := store.db.Exec(migrations[7].sql); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO schema_migrations VALUES (8, ?, ?)`, migrations[7].name, store.now().Unix()); err != nil {
		t.Fatal(err)
	}
	user, err := store.BootstrapAdmin(ctx, "Existing admin", "admin@example.test", "retained-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, "retained-session", user.ID, "browser", store.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	keyPath := path + ".sso-key"
	secret, err := auth.EncryptSSOSecret(keyPath, "legacy-secret", "tenant:client")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO sso_configuration (id, enabled, tenant_id, client_id, encrypted_secret, revision) VALUES (1,1,'tenant','client',?,'existing-revision')`, secret); err != nil {
		t.Fatal(err)
	}
	issuer := "https://login.microsoftonline.com/tenant/v2.0"
	if _, err := store.db.Exec(`INSERT INTO sso_identities VALUES (?,?,?)`, issuer, "subject", user.ID); err != nil {
		t.Fatal(err)
	}
	flow := ssoFlowFixture(store, "pending-before-upgrade")
	flow.Revision = "existing-revision"
	if err := store.CreateSSOFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	tables := []string{"users", "sessions", "sso_identities", "sso_flows"}
	before := snapshotSQLiteTables(t, store.db, tables)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		upgraded, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := upgraded.SSOConfiguration(ctx)
		if err != nil || cfg.Cloud != core.AzurePublic || !cfg.Enabled || cfg.TenantID != "tenant" || cfg.ClientID != "client" || cfg.Revision != "existing-revision" || !bytes.Equal(cfg.Secret, secret) {
			t.Fatalf("changed legacy settings: %+v, %v", cfg, err)
		}
		plain, err := auth.DecryptSSOSecret(keyPath, cfg.Secret, cfg.TenantID+":"+cfg.ClientID)
		if err != nil || plain != "legacy-secret" {
			t.Fatalf("legacy credential no longer decrypts: %v", err)
		}
		if got := snapshotSQLiteTables(t, upgraded.db, tables); !reflect.DeepEqual(got, before) {
			t.Fatal("migration changed users, sessions, identities or pending flows")
		}
		assertSSOCount(t, upgraded, "SELECT MAX(version) FROM schema_migrations", 12)
		if _, err := upgraded.db.Exec(`UPDATE sso_configuration SET cloud='https://untrusted.example'`); err == nil {
			t.Fatal("database accepted an unknown authority")
		}
		if err := upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
