package config

import "testing"

func TestEnvironmentDefaultsAndOverrides(t *testing.T) {
	for _, name := range []string{"S2D_ADDRESS", "S2D_DATABASE_PATH", "S2D_PUBLIC_URL", "S2D_WEB_DIR", "S2D_SECURE_COOKIES"} {
		t.Setenv(name, "")
	}
	got, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != ":8080" || got.DatabasePath != "./s2d.db" || got.SecureCookies {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	t.Setenv("S2D_ADDRESS", ":9090")
	t.Setenv("S2D_PUBLIC_URL", "https://simple.example/")
	t.Setenv("S2D_SECURE_COOKIES", "true")
	got, err = FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != ":9090" || got.PublicURL != "https://simple.example" || !got.SecureCookies {
		t.Fatalf("overrides not applied: %+v", got)
	}
}

func TestEnvironmentRejectsInvalidBoolean(t *testing.T) {
	t.Setenv("S2D_SECURE_COOKIES", "sometimes")
	if _, err := FromEnvironment(); err == nil {
		t.Fatal("expected invalid boolean error")
	}
}

func TestEnvironmentRejectsInvalidPublicURL(t *testing.T) {
	t.Setenv("S2D_SECURE_COOKIES", "false")
	for _, value := range []string{"example.com", "ftp://example.com", "https://example.com/application", "https://example.com?q=1"} {
		t.Setenv("S2D_PUBLIC_URL", value)
		if _, err := FromEnvironment(); err == nil {
			t.Fatalf("expected %q to be rejected", value)
		}
	}
}
