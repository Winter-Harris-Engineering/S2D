package cli

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthenticatedCLIRequestNeverFollowsRedirect(t *testing.T) {
	targetRequests := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetRequests++
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("source authorization = %q", request.Header.Get("Authorization"))
		}
		http.Redirect(w, request, target.URL+"/api/v1/me", http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	runner := New()
	runner.ConfigPath = t.TempDir() + "/config.json"
	if err := runner.saveConfig(Config{Server: source.URL, Token: "test-token"}); err != nil {
		t.Fatal(err)
	}
	err := runner.Run(context.Background(), []string{"api", "get", "/me"})
	var apiError *APIError
	if !errors.As(err, &apiError) || apiError.Status != http.StatusTemporaryRedirect || targetRequests != 0 {
		t.Fatalf("redirect error = %v, target requests = %d", err, targetRequests)
	}
}
