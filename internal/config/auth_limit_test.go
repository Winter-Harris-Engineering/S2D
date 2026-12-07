package config

import "testing"

func TestAuthenticationAttemptLimit(t *testing.T) {
	t.Setenv("S2D_SECURE_COOKIES", "false")
	t.Setenv("S2D_PUBLIC_URL", "http://localhost:8080")
	t.Setenv("S2D_AUTH_ATTEMPTS_PER_MINUTE", "42")
	config, err := FromEnvironment()
	if err != nil || config.AuthAttemptsPerMinute != 42 {
		t.Fatalf("config = %+v, err = %v", config, err)
	}
	for _, value := range []string{"invalid", "0", "10001"} {
		t.Setenv("S2D_AUTH_ATTEMPTS_PER_MINUTE", value)
		if _, err := FromEnvironment(); err == nil {
			t.Fatalf("invalid attempt limit %q was accepted", value)
		}
	}
}
