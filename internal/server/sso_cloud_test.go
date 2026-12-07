package server

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"s2d/internal/core"
)

func TestSSOCloudConfigurationAndCredentialBoundaries(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	for _, cloud := range []core.AzureCloud{core.AzureUSGovernment, core.AzureChina, core.AzurePublic} {
		pending := h.start("/")
		before, _ := h.store.SSOConfiguration(context.Background())
		body := map[string]any{"cloud": cloud, "enabled": true, "tenantId": ssoTestTenant, "clientId": ssoTestClient}
		assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", body, h.admin), 400)
		unchanged, _ := h.store.SSOConfiguration(context.Background())
		if unchanged.Cloud != before.Cloud || !bytes.Equal(unchanged.Secret, before.Secret) || unchanged.Revision != before.Revision {
			t.Fatal("rejected cloud change modified settings")
		}
		body["clientSecret"] = ssoTestSecret
		r := ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", body, h.admin)
		assertSSOStatus(t, r, 200)
		if !strings.Contains(r.Body.String(), `"cloud":"`+string(cloud)+`"`) || !strings.Contains(r.Body.String(), `"secretAvailable":true`) {
			t.Fatalf("settings=%s", r.Body)
		}
		assertSSOFailure(t, h.complete(pending, nil), "/login", "expired")
		cfg, _ := h.store.SSOConfiguration(context.Background())
		wrong := cfg
		wrong.Cloud = before.Cloud
		if _, err := (&Server{ssoKeyPath: h.options.SSOKeyPath}).ssoSecret(wrong); err == nil {
			t.Fatal("credential decrypted in a different cloud")
		}
		// Older API clients omitting cloud must preserve the selected authority.
		assertSSOStatus(t, h.configure(true, ""), 200)
		retained, _ := h.store.SSOConfiguration(context.Background())
		if retained.Cloud != cloud || !bytes.Equal(retained.Secret, cfg.Secret) {
			t.Fatal("omitted cloud changed credentials")
		}
		flow := h.start("/")
		// Provider profile is distinct per cloud so email collision policy is unchanged.
		h.provider.claims = func(claims map[string]any) { claims["email"] = string(cloud) + "@example.test" }
		assertSSOStatus(t, h.complete(flow, nil), 302)
	}
	for _, cloud := range []string{"", "unknown", "https://attacker.example", "PUBLIC"} {
		assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"cloud": cloud, "tenantId": ssoTestTenant, "clientId": ssoTestClient}, h.admin), 400)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "PUT", "/api/v1/admin/sso", map[string]any{"cloud": "china", "enabled": false, "tenantId": ssoTestTenant, "clientId": ssoTestClient}, h.admin), 200)
	cfg, _ := h.store.SSOConfiguration(context.Background())
	if cfg.Cloud != core.AzureChina || len(cfg.Secret) != 0 {
		t.Fatal("disabled cloud change retained old credential")
	}
}
