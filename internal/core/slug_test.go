package core

import "testing"

func TestSlugify(t *testing.T) {
	checks := map[string]string{
		"Engineering Workspace": "engineering-workspace",
		"  API / Platform_v2  ": "api-platform-v2",
		"Café Delivery":         "café-delivery",
		"---":                   "",
	}
	for input, expected := range checks {
		if actual := Slugify(input); actual != expected {
			t.Errorf("Slugify(%q) = %q, want %q", input, actual, expected)
		}
	}
}
