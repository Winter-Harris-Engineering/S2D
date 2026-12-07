package config

import (
	"strings"
	"testing"
)

func TestHTTPSPublicURLUsesSecureCookies(t *testing.T) {
	t.Setenv("S2D_PUBLIC_URL", "https://s2d.example.test")
	t.Setenv("S2D_SECURE_COOKIES", "")
	config, err := FromEnvironment()
	if err != nil || !config.SecureCookies {
		t.Fatalf("config = %+v, err = %v", config, err)
	}
	t.Setenv("S2D_SECURE_COOKIES", "false")
	if _, err := FromEnvironment(); err == nil || !strings.Contains(err.Error(), "must be true") {
		t.Fatalf("insecure HTTPS configuration error = %v", err)
	}
	t.Setenv("S2D_SECURE_COOKIES", "true")
	config, err = FromEnvironment()
	if err != nil || !config.SecureCookies {
		t.Fatalf("explicit secure config = %+v, err = %v", config, err)
	}
}
