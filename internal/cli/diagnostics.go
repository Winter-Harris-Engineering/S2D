package cli

import (
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"time"
)

var diagnosticRequestID = regexp.MustCompile(`^[A-Z2-7]{26,64}$`)

func (runner *Runner) debugLogger() *slog.Logger {
	if os.Getenv("S2D_CLI_DEBUG") != "1" || runner.Err == nil {
		return nil
	}
	return slog.New(slog.NewJSONHandler(runner.Err, &slog.HandlerOptions{Level: slog.LevelDebug})).With("component", "cli")
}

func (runner *Runner) doHTTP(client *http.Client, request *http.Request, destination string) (*http.Response, error) {
	started := time.Now()
	response, err := client.Do(request)
	if logger := runner.debugLogger(); logger != nil {
		duration := time.Since(started).Milliseconds()
		if err != nil {
			logger.Debug("connection failed", "destination", destination, "method", request.Method, "duration_ms", duration)
		} else {
			requestID := response.Header.Get("X-Request-ID")
			if !diagnosticRequestID.MatchString(requestID) {
				requestID = ""
			}
			logger.Debug("response received", "destination", destination, "method", request.Method,
				"status", response.StatusCode, "duration_ms", duration, "request_id", requestID)
		}
	}
	return response, err
}
