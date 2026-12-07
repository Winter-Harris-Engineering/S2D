package config

import (
	"strings"
	"testing"
)

func TestEnvironmentTrustedProxiesAndSetupToken(t *testing.T) {
	t.Setenv("S2D_PUBLIC_URL", "http://localhost:8080")
	t.Setenv("S2D_SECURE_COOKIES", "")
	t.Setenv("S2D_TRUSTED_PROXIES", " 172.16.5.4/12, 10.0.0.1 ,::ffff:192.0.2.5, 2001:db8::/48 ")
	t.Setenv("S2D_SETUP_TOKEN", "  preset-setup-token-123  ")
	got, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"172.16.0.0/12", "10.0.0.1/32", "192.0.2.5/32", "2001:db8::/48"}
	if len(got.TrustedProxies) != len(want) {
		t.Fatalf("trusted proxies = %v", got.TrustedProxies)
	}
	for index, prefix := range got.TrustedProxies {
		if prefix.String() != want[index] {
			t.Fatalf("trusted proxy %d = %s, want %s", index, prefix, want[index])
		}
	}
	if got.SetupToken != "preset-setup-token-123" {
		t.Fatalf("setup token = %q", got.SetupToken)
	}

	for _, value := range []string{"proxy.example", "10.0.0.1,", "fe80::1%eth0", "10.0.0.0/40"} {
		t.Setenv("S2D_TRUSTED_PROXIES", value)
		if _, err := FromEnvironment(); err == nil {
			t.Fatalf("expected trusted proxies %q to be rejected", value)
		}
	}
	t.Setenv("S2D_TRUSTED_PROXIES", "")
	for _, value := range []string{"too-short", strings.Repeat("x", 257)} {
		t.Setenv("S2D_SETUP_TOKEN", value)
		if _, err := FromEnvironment(); err == nil {
			t.Fatalf("expected setup token of length %d to be rejected", len(value))
		}
	}
	t.Setenv("S2D_SETUP_TOKEN", "")
	got, err = FromEnvironment()
	if err != nil || got.TrustedProxies != nil || got.SetupToken != "" {
		t.Fatalf("unset proxy and token = %+v, %v", got, err)
	}
}
