package cli

import (
	"context"
	"fmt"
	"net/http"

	"s2d/internal/releases"
)

// issueVersionsServer is the first server release with the label filter,
// partial issue updates, and issue versions.
const issueVersionsServer = "0.2.0"

// serverSupports reports whether the selected server's release, from its health
// response, is at least minimum. A version it cannot read counts as older.
func (runner *Runner) serverSupports(ctx context.Context, config Config, minimum string) (bool, string, error) {
	var health struct {
		Version string `json:"version"`
	}
	if err := runner.request(ctx, config, http.MethodGet, "/api/v1/health", nil, &health); err != nil {
		return false, "", err
	}
	version, err := releases.ParseVersion(health.Version)
	return err == nil && releases.CompareVersions(version, minimum) >= 0, health.Version, nil
}

// requireServer fails when a flag needs a newer server, instead of letting an
// older server ignore it.
func (runner *Runner) requireServer(ctx context.Context, config Config, minimum, flag string) error {
	supported, version, err := runner.serverSupports(ctx, config, minimum)
	if err != nil {
		return err
	}
	return newerServerError(supported, flag, minimum, config.Server, version)
}

func newerServerError(supported bool, flag, minimum, server, version string) error {
	if supported {
		return nil
	}
	return fmt.Errorf("%s requires S2D server %s or later; %s reports version %q", flag, minimum, server, version)
}
