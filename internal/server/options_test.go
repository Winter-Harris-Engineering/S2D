package server

import (
	"io"
	"log/slog"
	"net/http"
	"testing"

	"s2d/internal/store/sqlite"
)

// testSetupToken is the first administrator setup token used by test servers.
const testSetupToken = "test-setup-token-0123456789"

func testAppWithOptions(t *testing.T, options Options) http.Handler {
	t.Helper()
	store, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	if options.SetupToken == "" {
		options.SetupToken = testSetupToken
	}
	return New(store, options)
}
