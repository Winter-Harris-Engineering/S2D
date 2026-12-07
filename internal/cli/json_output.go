package cli

import (
	"context"
	"encoding/json"
	"net/url"
)

func (runner *Runner) writeJSON(value any) error {
	return json.NewEncoder(runner.Out).Encode(value)
}

func (runner *Runner) listJSON(ctx context.Context, config Config, path, key string, filters url.Values) error {
	items, err := collectPages[json.RawMessage](ctx, runner, config, path, key, filters)
	if err != nil {
		return err
	}
	return runner.writeJSON(items)
}
