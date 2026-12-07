package server

import (
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type authRateLimiter struct {
	mu        sync.Mutex
	limit     int
	now       func() time.Time
	windows   map[string]rateWindow
	swept     time.Time
	trusted   []netip.Prefix
	logger    *slog.Logger
	untrusted sync.Once
}

type rateWindow struct {
	started time.Time
	count   int
}

func newAuthRateLimiter(limit int, trusted []netip.Prefix, logger *slog.Logger) *authRateLimiter {
	return &authRateLimiter{limit: limit, now: time.Now, windows: map[string]rateWindow{}, trusted: trusted, logger: logger}
}

func (limiter *authRateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limited := (r.Method == http.MethodPost && limitedAuthPath(r.URL.Path)) || (r.Method == http.MethodGet && (r.URL.Path == "/api/v1/auth/entra/start" || r.URL.Path == "/api/v1/auth/entra/callback" || r.URL.Path == "/api/v1/auth/github/start" || r.URL.Path == "/api/v1/auth/github/callback"))
		if limiter.limit > 0 && limited && !limiter.allow(limiter.clientKey(r)) {
			w.Header().Set("Retry-After", "60")
			writeProblem(w, http.StatusTooManyRequests, "too many authentication attempts; try again later")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitedAuthPath(path string) bool {
	return path == "/api/v1/setup" || path == "/api/v1/auth/login" || path == "/api/v1/auth/device/start" || path == "/api/v1/auth/entra/start" || path == "/api/v1/auth/entra/callback" || path == "/api/v1/auth/github/start" || path == "/api/v1/auth/github/callback" || path == "/api/v1/account/sso/link" || path == "/api/v1/account/github/link"
}

// clientKey identifies the client for rate limiting. X-Forwarded-For counts
// only when the connection comes from a trusted proxy, and it is read from the
// right past trusted hops, so a client cannot choose its identity by sending
// its own header through a proxy that appends the real address.
func (limiter *authRateLimiter) clientKey(r *http.Request) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	client := peer.Addr().Unmap()
	forwarded := r.Header.Values("X-Forwarded-For")
	if !limiter.isTrusted(client) {
		if len(forwarded) > 0 {
			limiter.untrusted.Do(func() {
				limiter.logger.Warn("ignoring X-Forwarded-For from an untrusted peer; add your reverse proxy address to S2D_TRUSTED_PROXIES", "peer", client.String())
			})
		}
		return addressKey(client)
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	for index := len(hops) - 1; index >= 0; index-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[index]))
		if err != nil {
			break
		}
		client = hop.Unmap()
		if !limiter.isTrusted(client) {
			break
		}
	}
	return addressKey(client)
}

func (limiter *authRateLimiter) isTrusted(address netip.Addr) bool {
	for _, prefix := range limiter.trusted {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// addressKey groups IPv6 clients by /64, the usual smallest allocation to one
// network, so rotating addresses within it does not reset the limit.
func addressKey(address netip.Addr) string {
	if address.Is6() {
		prefix, _ := address.Prefix(64)
		return prefix.String()
	}
	return address.String()
}

func (limiter *authRateLimiter) allow(key string) bool {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := limiter.now()
	if now.Sub(limiter.swept) >= time.Minute {
		for client, window := range limiter.windows {
			if now.Sub(window.started) >= time.Minute {
				delete(limiter.windows, client)
			}
		}
		limiter.swept = now
	}
	window := limiter.windows[key]
	if window.started.IsZero() || now.Sub(window.started) >= time.Minute {
		limiter.windows[key] = rateWindow{started: now, count: 1}
		return true
	}
	if window.count >= limiter.limit {
		return false
	}
	window.count++
	limiter.windows[key] = window
	return true
}
