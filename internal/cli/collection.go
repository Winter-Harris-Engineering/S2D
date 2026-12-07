package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// collectPages consumes every server page so lookup commands are not limited to
// whichever results happen to fit in the first response.
func collectPages[T any](ctx context.Context, runner *Runner, config Config, path, key string, filters url.Values) ([]T, error) {
	all := make([]T, 0)
	cursor := ""
	for {
		values := url.Values{"limit": {"100"}}
		for name, entries := range filters {
			for _, entry := range entries {
				values.Add(name, entry)
			}
		}
		if cursor != "" {
			values.Set("cursor", cursor)
		}
		var result struct {
			Page struct {
				NextCursor string `json:"nextCursor"`
			} `json:"page"`
		}
		var raw map[string]json.RawMessage
		if err := runner.request(ctx, config, http.MethodGet, path+"?"+values.Encode(), nil, &raw); err != nil {
			return nil, err
		}
		var page []T
		if err := json.Unmarshal(raw[key], &page); err != nil {
			return nil, err
		}
		if value := raw["page"]; len(value) != 0 {
			if err := json.Unmarshal(value, &result.Page); err != nil {
				return nil, err
			}
		}
		all = append(all, page...)
		if result.Page.NextCursor == "" {
			return all, nil
		}
		cursor = result.Page.NextCursor
	}
}
