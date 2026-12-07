package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"s2d/internal/core"
)

func TestHealthReportsReleaseVersion(t *testing.T) {
	status, body, _ := perform(t, testApp(t), http.MethodGet, "/api/v1/health", nil, "")
	var result struct {
		Service    string `json:"service"`
		APIVersion string `json:"apiVersion"`
		Version    string `json:"version"`
	}
	if err := json.Unmarshal(body, &result); err != nil || status != http.StatusOK || result.Service != "s2d" || result.APIVersion != "v1" || result.Version != core.Version {
		t.Fatalf("health status=%d body=%s err=%v", status, body, err)
	}
}
