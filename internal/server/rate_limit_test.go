package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestRateLimitClientKey(t *testing.T) {
	var logs bytes.Buffer
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8:ffff::/48")}
	limiter := newAuthRateLimiter(1, trusted, slog.New(slog.NewJSONHandler(&logs, nil)))
	tests := []struct {
		name      string
		remote    string
		forwarded []string
		want      string
	}{
		{"unparseable peer", "peer", nil, "peer"},
		{"direct client", "203.0.113.7:4000", nil, "203.0.113.7"},
		{"untrusted peer cannot forward", "203.0.113.7:4000", []string{"198.51.100.1"}, "203.0.113.7"},
		{"untrusted warning is logged once", "203.0.113.8:4000", []string{"198.51.100.2"}, "203.0.113.8"},
		{"trusted proxy without header", "10.0.0.2:4000", nil, "10.0.0.2"},
		{"trusted proxy names the client", "10.0.0.2:4000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"forged entries are skipped", "10.0.0.2:4000", []string{"198.51.100.1, 203.0.113.9"}, "203.0.113.9"},
		{"chained trusted proxies", "10.0.0.2:4000", []string{"203.0.113.9", "10.0.0.5"}, "203.0.113.9"},
		{"invalid hop stops at the proxy", "10.0.0.2:4000", []string{"203.0.113.9, unknown"}, "10.0.0.2"},
		{"all hops trusted", "10.0.0.2:4000", []string{"10.0.0.7"}, "10.0.0.7"},
		{"mapped addresses are unmapped", "[::ffff:10.0.0.2]:4000", []string{"::ffff:203.0.113.9"}, "203.0.113.9"},
		{"IPv6 clients share their /64", "10.0.0.2:4000", []string{"2001:db8:1:2::ffff"}, "2001:db8:1:2::/64"},
		{"trusted IPv6 proxy", "[2001:db8:ffff::1]:4000", []string{"2001:db8:1:2::1"}, "2001:db8:1:2::/64"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
			request.RemoteAddr = test.remote
			for _, value := range test.forwarded {
				request.Header.Add("X-Forwarded-For", value)
			}
			if got := limiter.clientKey(request); got != test.want {
				t.Fatalf("client key = %q, want %q", got, test.want)
			}
		})
	}
	if strings.Count(logs.String(), "ignoring X-Forwarded-For") != 1 || !strings.Contains(logs.String(), `"peer":"203.0.113.7"`) {
		t.Fatalf("untrusted proxy warning = %s", logs.String())
	}
}

func TestRateLimitSweepsExpiredWindows(t *testing.T) {
	limiter := newAuthRateLimiter(1, nil, discardLogger())
	now := time.Unix(1000, 0)
	limiter.now = func() time.Time { return now }
	limiter.allow("expired")
	now = now.Add(30 * time.Second)
	limiter.allow("active")
	now = now.Add(31 * time.Second)
	limiter.allow("new")
	if _, ok := limiter.windows["expired"]; ok {
		t.Fatal("an expired window was retained")
	}
	if _, ok := limiter.windows["active"]; !ok {
		t.Fatal("an active window was removed")
	}
}

func TestTrustedProxyClientsHaveSeparateLimits(t *testing.T) {
	app := testAppWithOptions(t, Options{PublicURL: "http://simple.test", AuthAttemptsPerMinute: 1, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}})
	login := func(client string) int {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"nobody@example.com","password":"wrong password"}`))
		request.RemoteAddr = "10.0.0.2:4000"
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Forwarded-For", client)
		recorder := httptest.NewRecorder()
		app.ServeHTTP(recorder, request)
		return recorder.Code
	}
	if first, second := login("203.0.113.1"), login("203.0.113.2"); first != http.StatusUnauthorized || second != http.StatusUnauthorized {
		t.Fatalf("clients behind one proxy shared a limit: %d, %d", first, second)
	}
	if status := login("203.0.113.1"); status != http.StatusTooManyRequests {
		t.Fatalf("a repeated client was not limited: %d", status)
	}
}
