package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"s2d/internal/core"
)

// Public GitHub releases need no S2D session or publisher credential.
const defaultReleaseAPI = "https://api.github.com/repos/Winter-Harris-Engineering/S2D/releases"
const maxReleaseBinary = 128 << 20

// The repository also publishes server releases, tagged vX.Y.Z. CLI releases
// are tagged cli-vX.Y.Z; a vX.Y.Z release counts as a CLI release only when it
// includes the CLI, as releases did before the two were released separately.
const (
	cliTagPrefix = "cli-v"
	// The release list is not ordered by version, so the CLI reads every page
	// of GitHub's largest page size, up to maxReleaseListPages.
	releaseListPageSize = 100
	maxReleaseListPages = 10
	maxReleaseList      = 8 << 20
	maxReleaseMetadata  = 1 << 20
)

var errReleaseNotFound = errors.New("HTTP 404 from release host")

var (
	updateGOOS       = runtime.GOOS
	updateGOARCH     = runtime.GOARCH
	updateExecutable = os.Executable
	updateCreateTemp = os.CreateTemp
	updateChmod      = (*os.File).Chmod
	updateClose      = (*os.File).Close
	updateReplace    = replaceCLI
)

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type cliRelease struct {
	Tag        string         `json:"tag_name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

func (runner *Runner) updateCommand(ctx context.Context, args []string) error {
	flags := newCommandFlags("update")
	check := flags.Bool("check")
	version := flags.String("version")
	releaseAPI := flags.String("release-api")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: s2d update [--check] [--version <version>] [--release-api <URL>]")
	}
	base, err := validateReleaseAPI(*releaseAPI)
	if err != nil {
		return err
	}
	if *version != "" {
		if _, err := parseReleaseVersion(*version); err != nil {
			return err
		}
	}
	assetName, err := releaseBinaryName(updateGOOS, updateGOARCH)
	if err != nil {
		return err
	}
	var release cliRelease
	if *version == "" {
		release, err = runner.newestCLIRelease(ctx, base, assetName)
	} else {
		release, err = runner.taggedCLIRelease(ctx, base, strings.TrimPrefix(*version, "v"), assetName)
	}
	if err != nil {
		return fmt.Errorf("read CLI release: %w", err)
	}
	targetVersion, ok := cliReleaseVersion(release, assetName)
	if !ok || release.Draft || release.Prerelease {
		return errors.New("release is not a stable s2d version")
	}
	if *version != "" && targetVersion != strings.TrimPrefix(*version, "v") {
		return errors.New("release tag does not match requested version")
	}
	current, err := parseReleaseVersion(core.Version)
	if err != nil {
		return fmt.Errorf("current CLI version: %w", err)
	}
	if *version == "" && compareReleaseVersions(targetVersion, current) < 0 {
		return fmt.Errorf("newest CLI release %s is older than installed %s; use --version to select it explicitly", targetVersion, current)
	}
	if *check {
		return runner.updateResult(*flags.Bool("json"), current, targetVersion, "checked", "Installed: %s\nAvailable: %s\n", current, targetVersion)
	}
	if targetVersion == current {
		return runner.updateResult(*flags.Bool("json"), current, targetVersion, "unchanged", "s2d v%s is already installed\n", current)
	}
	binaryURL, err := releaseAssetURL(base, release.Tag, release.Assets, assetName)
	if err != nil {
		return err
	}
	sumsURL, err := releaseAssetURL(base, release.Tag, release.Assets, "SHA256SUMS")
	if err != nil {
		return err
	}
	sums, err := runner.getReleaseBytes(ctx, sumsURL, 64<<10)
	if err != nil {
		return fmt.Errorf("download SHA256SUMS: %w", err)
	}
	expectedHash, err := checksumForAsset(sums, assetName)
	if err != nil {
		return err
	}
	executable := runner.UpdateExecutable
	if executable == "" {
		executable, err = updateExecutable()
		if err != nil {
			return fmt.Errorf("locate installed CLI: %w", err)
		}
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return fmt.Errorf("resolve installed CLI: %w", err)
	}
	staged, err := updateCreateTemp(filepath.Dir(executable), ".s2d-update-*"+filepath.Ext(assetName))
	if err != nil {
		return fmt.Errorf("stage beside installed CLI: %w", err)
	}
	retainStaged := false
	defer func() {
		if !retainStaged {
			_ = os.Remove(staged.Name())
		}
	}()
	defer staged.Close()
	if err := runner.downloadReleaseBinary(ctx, binaryURL, staged, expectedHash); err != nil {
		return err
	}
	if err := updateChmod(staged, 0o755); err != nil {
		return fmt.Errorf("make staged CLI executable: %w", err)
	}
	if err := updateClose(staged); err != nil {
		return fmt.Errorf("close staged CLI: %w", err)
	}
	verifyContext, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(verifyContext, staged.Name(), "version", "--json").Output()
	if err != nil {
		return fmt.Errorf("run staged CLI: %w", err)
	}
	var identity struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(output, &identity); err != nil || identity.Version != targetVersion {
		return errors.New("staged CLI reports the wrong version")
	}
	deferred, err := updateReplace(executable, staged.Name())
	if err != nil {
		return fmt.Errorf("replace installed CLI: %w", err)
	}
	if deferred {
		retainStaged = true
		return runner.updateResult(*flags.Bool("json"), current, targetVersion, "pending", "Verified s2d v%s; replacement will finish after this command exits\n", targetVersion)
	}
	return runner.updateResult(*flags.Bool("json"), current, targetVersion, "updated", "Updated s2d from v%s to v%s\n", current, targetVersion)
}

// newestCLIRelease returns the highest stable CLI release in the release list.
func (runner *Runner) newestCLIRelease(ctx context.Context, base, assetName string) (cliRelease, error) {
	var releases []cliRelease
	for page := 1; page <= maxReleaseListPages; page++ {
		var batch []cliRelease
		if err := runner.getReleaseJSON(ctx, fmt.Sprintf("%s?per_page=%d&page=%d", base, releaseListPageSize, page), maxReleaseList, &batch); err != nil {
			return cliRelease{}, err
		}
		releases = append(releases, batch...)
		if len(batch) < releaseListPageSize {
			break
		}
	}
	newest, ok := selectCLIRelease(releases, assetName)
	if !ok {
		return cliRelease{}, errors.New("no stable CLI release is published")
	}
	return newest, nil
}

// selectCLIRelease picks the highest stable CLI release. When a version has
// both tag forms, the cli-v release wins.
func selectCLIRelease(releases []cliRelease, assetName string) (cliRelease, bool) {
	var newest cliRelease
	newestVersion := ""
	for _, release := range releases {
		version, ok := cliReleaseVersion(release, assetName)
		if !ok || release.Draft || release.Prerelease {
			continue
		}
		if newestVersion != "" {
			comparison := compareReleaseVersions(version, newestVersion)
			if comparison < 0 || (comparison == 0 && !strings.HasPrefix(release.Tag, cliTagPrefix)) {
				continue
			}
		}
		newest, newestVersion = release, version
	}
	return newest, newestVersion != ""
}

// taggedCLIRelease reads release cli-vVERSION, or else vVERSION when it
// includes this platform's CLI.
func (runner *Runner) taggedCLIRelease(ctx context.Context, base, version, assetName string) (cliRelease, error) {
	var release cliRelease
	err := runner.getReleaseJSON(ctx, base+"/tags/"+cliTagPrefix+version, maxReleaseMetadata, &release)
	if !errors.Is(err, errReleaseNotFound) {
		return release, err
	}
	err = runner.getReleaseJSON(ctx, base+"/tags/v"+version, maxReleaseMetadata, &release)
	if errors.Is(err, errReleaseNotFound) || (err == nil && !hasReleaseAsset(release.Assets, assetName)) {
		return cliRelease{}, fmt.Errorf("no CLI release %s is published for this platform", version)
	}
	return release, err
}

// cliReleaseVersion returns the version of a CLI release, and false for any
// other release.
func cliReleaseVersion(release cliRelease, assetName string) (string, bool) {
	tag := release.Tag
	if strings.HasPrefix(tag, cliTagPrefix) {
		tag = strings.TrimPrefix(tag, "cli-")
	} else if !strings.HasPrefix(tag, "v") || !hasReleaseAsset(release.Assets, assetName) {
		return "", false
	}
	version, err := parseReleaseVersion(tag)
	return version, err == nil
}

func hasReleaseAsset(assets []releaseAsset, name string) bool {
	for _, asset := range assets {
		if asset.Name == name {
			return true
		}
	}
	return false
}

func releaseBinaryName(goos, goarch string) (string, error) {
	if goos != "linux" && goos != "windows" {
		return "", fmt.Errorf("no CLI release for %s/%s", goos, goarch)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return "", fmt.Errorf("no CLI release for %s/%s", goos, goarch)
	}
	name := "s2d-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name, nil
}

func validateReleaseAPI(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(value, "/"))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("release API must be an HTTPS URL without credentials, query, or fragment")
	}
	if parsed.Scheme != "https" {
		host := parsed.Hostname()
		if parsed.Scheme != "http" || (host != "localhost" && net.ParseIP(host) == nil) || !isLoopback(host) {
			return "", errors.New("release API must use HTTPS (HTTP is allowed only for loopback tests)")
		}
	}
	if !strings.HasSuffix(parsed.Path, "/releases") {
		return "", errors.New("release API must end in /releases")
	}
	return parsed.String(), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	address := net.ParseIP(host)
	return address != nil && address.IsLoopback()
}

func releaseAssetURL(base, tag string, assets []releaseAsset, name string) (string, error) {
	var result string
	baseURL, _ := url.Parse(base)
	githubRepo := ""
	if baseURL.Scheme == "https" && baseURL.Host == "api.github.com" && strings.HasPrefix(baseURL.Path, "/repos/") && strings.HasSuffix(baseURL.Path, "/releases") {
		githubRepo = strings.TrimSuffix(strings.TrimPrefix(baseURL.Path, "/repos/"), "/releases")
		if len(strings.Split(githubRepo, "/")) != 2 {
			githubRepo = ""
		}
	}
	for _, asset := range assets {
		if asset.Name != name {
			continue
		}
		if result != "" {
			return "", fmt.Errorf("duplicate release asset %s", name)
		}
		parsed, err := url.Parse(asset.URL)
		if err != nil {
			return "", fmt.Errorf("release asset %s has an unsafe URL", name)
		}
		validOrigin := baseURL.Host != "api.github.com" && parsed.Scheme == baseURL.Scheme && parsed.Host == baseURL.Host && parsed.Path != ""
		if githubRepo != "" {
			validOrigin = parsed.Scheme == "https" && parsed.Host == "github.com" && parsed.Path == "/"+githubRepo+"/releases/download/"+tag+"/"+name
		}
		if !validOrigin || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", fmt.Errorf("release asset %s has an unsafe URL", name)
		}
		result = parsed.String()
	}
	if result == "" {
		return "", fmt.Errorf("release is missing %s", name)
	}
	return result, nil
}

func (runner *Runner) getReleaseJSON(ctx context.Context, endpoint string, maximum int64, output any) error {
	data, err := runner.getReleaseBytes(ctx, endpoint, maximum)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, output); err != nil {
		return fmt.Errorf("decode release: %w", err)
	}
	return nil
}

func (runner *Runner) releaseResponse(ctx context.Context, endpoint string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/octet-stream, application/json")
	client := *runner.HTTPClient
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if !allowedReleaseRedirect(next.URL, via) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	response, err := runner.doHTTP(&client, request, "release")
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			return nil, errReleaseNotFound
		}
		return nil, fmt.Errorf("HTTP %d from release host", response.StatusCode)
	}
	return response, nil
}

func allowedReleaseRedirect(next *url.URL, via []*http.Request) bool {
	if len(via) == 0 || len(via) > 3 || via[0].URL.Scheme != "https" || via[0].URL.Host != "github.com" || !strings.Contains(via[0].URL.Path, "/releases/download/") || next.Scheme != "https" {
		return false
	}
	return next.Host == "release-assets.githubusercontent.com" || next.Host == "objects.githubusercontent.com"
}

func (runner *Runner) getReleaseBytes(ctx context.Context, endpoint string, maximum int64) ([]byte, error) {
	response, err := runner.releaseResponse(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maximum {
		return nil, errors.New("release response exceeds size limit")
	}
	return data, nil
}

func (runner *Runner) downloadReleaseBinary(ctx context.Context, endpoint string, output io.Writer, expected [sha256.Size]byte) error {
	response, err := runner.releaseResponse(ctx, endpoint)
	if err != nil {
		return fmt.Errorf("download CLI: %w", err)
	}
	defer response.Body.Close()
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(output, hash), io.LimitReader(response.Body, maxReleaseBinary+1))
	if err != nil {
		return fmt.Errorf("write staged CLI: %w", err)
	}
	if count == 0 || count > maxReleaseBinary {
		return errors.New("CLI asset is empty or exceeds size limit")
	}
	if !equalSHA256(hash.Sum(nil), expected[:]) {
		return errors.New("CLI asset SHA256 does not match release checksum")
	}
	return nil
}

func equalSHA256(actual, expected []byte) bool {
	if len(actual) != len(expected) {
		return false
	}
	var difference byte
	for index := range actual {
		difference |= actual[index] ^ expected[index]
	}
	return difference == 0
}

func checksumForAsset(data []byte, name string) ([sha256.Size]byte, error) {
	var result [sha256.Size]byte
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[1] != name {
			continue
		}
		if found {
			return result, fmt.Errorf("duplicate checksum for %s", name)
		}
		decoded, err := hex.DecodeString(fields[0])
		if err != nil || len(decoded) != sha256.Size {
			return result, fmt.Errorf("invalid checksum for %s", name)
		}
		copy(result[:], decoded)
		found = true
	}
	if !found {
		return result, fmt.Errorf("missing checksum for %s", name)
	}
	return result, nil
}

func parseReleaseVersion(value string) (string, error) {
	value = strings.TrimPrefix(value, "v")
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid release version %q", value)
	}
	for _, part := range parts {
		number, err := strconv.ParseUint(part, 10, 32)
		if err != nil || strconv.FormatUint(number, 10) != part {
			return "", fmt.Errorf("invalid release version %q", value)
		}
	}
	return value, nil
}

func compareReleaseVersions(left, right string) int {
	leftParts, rightParts := strings.Split(left, "."), strings.Split(right, ".")
	for index := 0; index < 3; index++ {
		leftNumber, _ := strconv.ParseUint(leftParts[index], 10, 32)
		rightNumber, _ := strconv.ParseUint(rightParts[index], 10, 32)
		if leftNumber < rightNumber {
			return -1
		}
		if leftNumber > rightNumber {
			return 1
		}
	}
	return 0
}
