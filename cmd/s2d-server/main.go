package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/config"
	"s2d/internal/core"
	"s2d/internal/releases"
	appserver "s2d/internal/server"
	"s2d/internal/store/sqlite"
)

var (
	loadSettings   = config.FromEnvironment
	openStore      = sqlite.Open
	restoreStore   = sqlite.Restore
	newHandler     = appserver.New
	listenAndServe = (*http.Server).ListenAndServe
	shutdownServer = (*http.Server).Shutdown
	notifyContext  = signal.NotifyContext
	exit           = os.Exit
	setupRequired  = (*sqlite.Store).SetupRequired
	newSetupToken  = appauth.NewToken
	releaseClient  = releases.HTTPClient
	releaseOutput  = io.Writer(os.Stdout)
	setupOutput    = io.Writer(os.Stdout)
)

const usage = "usage: s2d-server [serve|version|backup <destination>|restore <source>|release-version [X.Y.Z]|release-asset <name> <X.Y.Z>]"

func main() {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("S2D_LOG_LEVEL"), "debug") {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(logOutput(os.Args[1:]), &slog.HandlerOptions{Level: level})).With("component", "server")
	exit(run(logger, os.Args[1:]...))
}

// logOutput keeps diagnostics out of the release commands' stdout results.
func logOutput(args []string) io.Writer {
	if len(args) > 0 && strings.HasPrefix(args[0], "release-") {
		return os.Stderr
	}
	return os.Stdout
}

func run(logger *slog.Logger, args ...string) int {
	if len(args) == 1 && args[0] == "version" {
		logger.Info("s2d-server", "version", core.Version)
		return 0
	}
	settings, err := loadSettings()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		return 1
	}
	if len(args) > 0 && args[0] != "serve" {
		return runOperation(logger, settings, args)
	}
	if len(args) > 1 {
		logger.Error(usage)
		return 2
	}
	return serve(logger, settings)
}

func runOperation(logger *slog.Logger, settings config.Config, args []string) int {
	switch {
	case len(args) == 2 && (args[0] == "backup" || args[0] == "restore"):
	case args[0] == "release-version" && len(args) <= 2, args[0] == "release-asset" && len(args) == 3:
		return runRelease(logger, settings, args)
	default:
		logger.Error(usage)
		return 2
	}
	if args[0] == "restore" {
		if err := restoreStore(args[1], settings.DatabasePath); err != nil {
			logger.Error("database restore failed", "error", err)
			return 1
		}
		logger.Info("database restored", "source", args[1], "destination", settings.DatabasePath)
		return 0
	}
	store, err := openStore(settings.DatabasePath)
	if err != nil {
		logger.Error("database initialization failed", "error", err)
		return 1
	}
	defer store.Close()
	if err := store.Backup(context.Background(), args[1]); err != nil {
		logger.Error("database backup failed", "error", err)
		return 1
	}
	logger.Info("database backup created", "destination", args[1])
	return 0
}

// runRelease serves the host update script. Running inside the installation,
// it reads the release source and access token saved on the Updates page, so
// the token never leaves the server.
func runRelease(logger *slog.Logger, settings config.Config, args []string) int {
	store, err := openStore(settings.DatabasePath)
	if err != nil {
		logger.Error("database initialization failed", "error", err)
		return 1
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	updateSettings, err := store.UpdateSettings(ctx)
	if err != nil {
		logger.Error("update settings unavailable", "error", err)
		return 1
	}
	source, client, err := releases.Open(updateSettings, settings.DatabasePath+".sso-key", releaseClient())
	if err != nil {
		logger.Error("release source unavailable", "repository", updateSettings.Repository, "error", err)
		return 1
	}
	if args[0] == "release-version" {
		release, err := selectRelease(ctx, client, source, args[1:])
		if err != nil {
			logger.Error("release lookup failed", "repository", source.Repository, "error", err)
			return 1
		}
		fmt.Fprintln(releaseOutput, release.Version)
		return 0
	}
	release, err := client.Tagged(ctx, source, args[2])
	var asset []byte
	if err == nil {
		asset, err = client.Asset(ctx, source, release, args[1])
	}
	if err != nil {
		logger.Error("release asset download failed", "repository", source.Repository, "asset", args[1], "error", err)
		return 1
	}
	_, _ = releaseOutput.Write(asset)
	return 0
}

// selectRelease returns the named server release, or the newest one unless it
// is older than this server, which only an explicit version may install.
func selectRelease(ctx context.Context, client releases.Client, source releases.Source, version []string) (releases.Release, error) {
	if len(version) == 1 {
		return client.Tagged(ctx, source, version[0])
	}
	release, err := client.Newest(ctx, source)
	if err == nil && releases.CompareVersions(release.Version, core.Version) < 0 {
		return releases.Release{}, fmt.Errorf("the newest server release %s is older than this server's %s; name the version to install it", release.Version, core.Version)
	}
	return release, err
}

// prepareSetup returns the token that the first administrator setup request
// must present, or an empty string when setup is already complete. Without a
// configured token it generates one and writes it to the server log, which only
// the host operator can read: in the JSON record for log tooling, then on a
// plain line that is easy to copy.
func prepareSetup(logger *slog.Logger, store *sqlite.Store, configured string) (string, error) {
	required, err := setupRequired(store, context.Background())
	if err != nil || !required {
		return "", err
	}
	if configured != "" {
		logger.Warn("first administrator setup is required; enter the token from S2D_SETUP_TOKEN on the setup page")
		return configured, nil
	}
	token, _, err := newSetupToken(24)
	if err != nil {
		return "", err
	}
	logger.Warn("first administrator setup is required; enter this one-time setup token on the setup page", "setup_token", token)
	fmt.Fprintf(setupOutput, "S2D setup token: %s\n", token)
	return token, nil
}

func serve(logger *slog.Logger, settings config.Config) int {
	store, err := openStore(settings.DatabasePath)
	if err != nil {
		logger.Error("database initialization failed", "error", err)
		return 1
	}
	defer store.Close()

	logger.Info("database ready")
	setupToken, err := prepareSetup(logger, store, settings.SetupToken)
	if err != nil {
		logger.Error("setup check failed", "error", err)
		return 1
	}
	shutdownContext, stop := notifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := newHandler(store, appserver.Options{
		PublicURL: settings.PublicURL, WebDir: settings.WebDir, SecureCookies: settings.SecureCookies,
		AuthAttemptsPerMinute: settings.AuthAttemptsPerMinute, Logger: logger,
		SSOKeyPath:     settings.DatabasePath + ".sso-key",
		TrustedProxies: settings.TrustedProxies,
		SetupToken:     setupToken,
		Background:     shutdownContext,
	})
	httpServer := &http.Server{
		Addr:              settings.Address,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-shutdownContext.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := shutdownServer(httpServer, ctx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	}()

	logger.Info("server started", "address", settings.Address, "version", core.Version)
	err = listenAndServe(httpServer)
	stop()
	<-shutdownDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server stopped unexpectedly", "error", err)
		return 1
	}
	logger.Info("server stopped")
	return 0
}
