package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const requestIDHeader = "X-Request-ID"

func (s *Server) logSSOResult(r *http.Request, provider, outcome string) {
	s.logger.Info("SSO result", "provider", provider, "outcome", outcome,
		"request_id", middleware.GetReqID(r.Context()))
}

func (s *Server) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := rand.Text()
		w.Header().Set(requestIDHeader, id)
		r = r.WithContext(context.WithValue(r.Context(), middleware.RequestIDKey, id))
		response := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		started := time.Now()
		next.ServeHTTP(response, r)
		status := response.Status()
		if status == 0 {
			status = http.StatusOK
		}
		// Router templates keep user-supplied path segments out of the console.
		route := chi.RouteContext(r.Context()).RoutePattern()
		if route == "" {
			route = "unmatched"
		}
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status == http.StatusTooManyRequests:
			level = slog.LevelWarn
		case status < 400 && (route == "/api/v1/health" || route == "/api/v1/ready" ||
			(r.Method == http.MethodGet && route == "/api/v1/admin/updates") || strings.HasPrefix(r.URL.Path, "/assets/")):
			level = slog.LevelDebug
		}
		s.logger.Log(r.Context(), level, "request", "method", r.Method, "route", route,
			"status", status, "duration_ms", time.Since(started).Milliseconds(), "request_id", id)
	})
}

func (s *Server) recoverRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if failure := recover(); failure != nil {
				if failure == http.ErrAbortHandler {
					panic(failure)
				}
				s.logger.Error("request panicked", "panic_type", fmt.Sprintf("%T", failure),
					"request_id", middleware.GetReqID(r.Context()))
				if w.(middleware.WrapResponseWriter).Status() == 0 {
					writeProblem(w, http.StatusInternalServerError, "an internal error occurred")
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}
