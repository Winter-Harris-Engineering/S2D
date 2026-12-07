package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestRequestLoggingUsesRouteAndServerGeneratedID(t *testing.T) {
	var logs bytes.Buffer
	s := &Server{logger: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	router := chi.NewRouter()
	router.Use(s.requestLogger, s.recoverRequests)
	router.Get("/projects/{id}", func(http.ResponseWriter, *http.Request) {})
	router.Get("/api/v1/ready", func(http.ResponseWriter, *http.Request) {})
	router.Get("/limited", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) })
	router.Get("/panics", func(http.ResponseWriter, *http.Request) { panic("panic-secret") })
	router.Get("/partial", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(200)
		panic("partial-secret")
	})
	for _, tc := range []struct {
		path, route, level string
		status             int
	}{
		{"/projects/private-segment?code=oauth-secret", "/projects/{id}", "INFO", 200},
		{"/api/v1/ready", "/api/v1/ready", "DEBUG", 200},
		{"/limited", "/limited", "WARN", 429},
		{"/not-found", "unmatched", "INFO", 404},
		{"/panics", "/panics", "ERROR", 500},
		{"/partial", "/partial", "INFO", 200},
	} {
		t.Run(tc.route, func(t *testing.T) {
			logs.Reset()
			r := httptest.NewRequest(http.MethodGet, tc.path, nil)
			r.Header.Set(requestIDHeader, "client-secret")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.status || strings.Contains(logs.String(), "secret") || strings.Contains(logs.String(), "private-segment") {
				t.Fatalf("status=%d logs=%s", w.Code, logs.String())
			}
			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			var record struct {
				Status    int    `json:"status"`
				Level     string `json:"level"`
				Route     string `json:"route"`
				RequestID string `json:"request_id"`
			}
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &record); err != nil {
				t.Fatal(err)
			}
			if record.Status != tc.status || record.Level != tc.level || record.Route != tc.route ||
				record.RequestID == "" || record.RequestID != w.Header().Get(requestIDHeader) {
				t.Fatalf("unexpected request record: %+v", record)
			}
		})
	}
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("the abort sentinel must reach net/http")
		}
	}()
	wrapped := s.requestLogger(s.recoverRequests(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	})))
	wrapped.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
