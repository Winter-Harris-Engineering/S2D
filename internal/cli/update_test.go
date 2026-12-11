package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestReleaseVersionAndURLValidation(t *testing.T) {
	for _, value := range []string{"1.0.1", "v1.2.10", "12.345.0"} {
		if _, err := parseReleaseVersion(value); err != nil {
			t.Fatalf("valid version %q: %v", value, err)
		}
	}
	for _, value := range []string{"", "v", "1.2", "1.2.3.4", "1.02.3", "1.2.-3", "1.2.3-beta", "1.2.4294967296"} {
		if _, err := parseReleaseVersion(value); err == nil {
			t.Fatalf("invalid version accepted: %q", value)
		}
	}
	if compareReleaseVersions("1.2.3", "1.2.3") != 0 || compareReleaseVersions("1.2.3", "1.2.4") >= 0 || compareReleaseVersions("2.0.0", "1.9.9") <= 0 {
		t.Fatal("version comparison failed")
	}
	if _, err := validateReleaseAPI(defaultReleaseAPI); err != nil {
		t.Fatal(err)
	}
	if _, err := validateReleaseAPI("http://127.0.0.1:1234/api/v1/repos/test/s2d/releases"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "https://user@example.com/releases", "https://example.com/releases?token=x", "https://example.com/releases#f", "http://example.com/releases", "ftp://example.com/releases", "https://example.com/other"} {
		if _, err := validateReleaseAPI(value); err == nil {
			t.Errorf("unsafe release API accepted: %q", value)
		}
	}
	if !isLoopback("localhost") || !isLoopback("::1") || isLoopback("example.com") {
		t.Fatal("loopback validation failed")
	}
	for _, check := range []struct{ goos, arch, want string }{{"linux", "amd64", "s2d-linux-amd64"}, {"windows", "arm64", "s2d-windows-arm64.exe"}} {
		got, err := releaseBinaryName(check.goos, check.arch)
		if err != nil || got != check.want {
			t.Fatalf("binary name %s/%s = %s, %v", check.goos, check.arch, got, err)
		}
	}
	for _, check := range []struct{ goos, arch string }{{"darwin", "amd64"}, {"linux", "386"}} {
		if _, err := releaseBinaryName(check.goos, check.arch); err == nil {
			t.Fatalf("unsupported platform accepted: %+v", check)
		}
	}
}

func TestReleaseAssetsAndChecksums(t *testing.T) {
	base := "https://gitea.example/api/v1/repos/a/b/releases"
	assets := []releaseAsset{{Name: "s2d-linux-amd64", URL: "https://gitea.example/attachments/1"}}
	if result, err := releaseAssetURL(base, "v1.0.2", assets, "s2d-linux-amd64"); err != nil || result != assets[0].URL {
		t.Fatalf("asset = %q, %v", result, err)
	}
	for _, list := range [][]releaseAsset{
		{}, append(assets, assets[0]),
		{{Name: "s2d-linux-amd64", URL: "https://evil.example/asset"}},
		{{Name: "s2d-linux-amd64", URL: "https://gitea.example/asset?token=x"}},
	} {
		if _, err := releaseAssetURL(base, "v1.0.2", list, "s2d-linux-amd64"); err == nil {
			t.Errorf("unsafe asset list accepted: %+v", list)
		}
	}
	githubAsset := releaseAsset{Name: "s2d-linux-amd64", URL: "https://github.com/Winter-Harris-Engineering/S2D/releases/download/v1.0.0/s2d-linux-amd64"}
	if got, err := releaseAssetURL(defaultReleaseAPI, "v1.0.0", []releaseAsset{githubAsset}, githubAsset.Name); err != nil || got != githubAsset.URL {
		t.Fatalf("GitHub asset = %q, %v", got, err)
	}
	for _, assetURL := range []string{
		"https://github.com/other/S2D/releases/download/v1.0.0/s2d-linux-amd64",
		"https://github.com/Winter-Harris-Engineering/S2D/releases/download/v1.0.1/s2d-linux-amd64",
		"https://github.com/Winter-Harris-Engineering/S2D/releases/download/v1.0.0/SHA256SUMS",
		"https://github.com/Winter-Harris-Engineering/S2D/releases/download/v1.0.0/s2d-linux-amd64?x=1",
		"https://evil.example/s2d-linux-amd64",
	} {
		if _, err := releaseAssetURL(defaultReleaseAPI, "v1.0.0", []releaseAsset{{Name: githubAsset.Name, URL: assetURL}}, githubAsset.Name); err == nil {
			t.Errorf("unsafe GitHub asset accepted: %s", assetURL)
		}
	}
	if _, err := releaseAssetURL(defaultReleaseAPI, "v1.0.0", []releaseAsset{{Name: githubAsset.Name, URL: "%"}}, githubAsset.Name); err == nil {
		t.Fatal("accepted malformed asset URL")
	}
	if _, err := releaseAssetURL("https://api.github.com/repos/owner/repo/extra/releases", "v1.0.0", []releaseAsset{githubAsset}, githubAsset.Name); err == nil {
		t.Fatal("accepted invalid GitHub repository path")
	}
	hash := sha256.Sum256([]byte("binary"))
	line := fmt.Sprintf("%x  s2d-linux-amd64", hash)
	got, err := checksumForAsset([]byte(line+"\n"), "s2d-linux-amd64")
	if err != nil || got != hash {
		t.Fatalf("checksum = %x, %v", got, err)
	}
	for _, input := range []string{"", line + "\n" + line, "bad  s2d-linux-amd64", "abcd  other"} {
		if _, err := checksumForAsset([]byte(input), "s2d-linux-amd64"); err == nil {
			t.Errorf("invalid checksum accepted: %q", input)
		}
	}
	if !equalSHA256(hash[:], hash[:]) || equalSHA256(hash[:], []byte("short")) || equalSHA256(hash[:], make([]byte, 32)) {
		t.Fatal("hash equality failed")
	}
}

func TestGitHubAssetRedirectBoundary(t *testing.T) {
	start, _ := url.Parse("https://github.com/Winter-Harris-Engineering/S2D/releases/download/v1.0.0/SHA256SUMS")
	cdn, _ := url.Parse("https://release-assets.githubusercontent.com/download")
	objects, _ := url.Parse("https://objects.githubusercontent.com/download")
	if !allowedReleaseRedirect(cdn, []*http.Request{{URL: start}}) || !allowedReleaseRedirect(objects, []*http.Request{{URL: start}}) {
		t.Fatal("GitHub asset delivery redirect rejected")
	}
	for _, target := range []string{"http://release-assets.githubusercontent.com/download", "https://evil.example/download", "https://github.com/login"} {
		parsed, _ := url.Parse(target)
		if allowedReleaseRedirect(parsed, []*http.Request{{URL: start}}) {
			t.Fatalf("unsafe redirect accepted: %s", target)
		}
	}
	if allowedReleaseRedirect(cdn, nil) || allowedReleaseRedirect(cdn, []*http.Request{{URL: &url.URL{Scheme: "http", Host: "localhost", Path: "/releases/download/x"}}}) {
		t.Fatal("accepted redirect from untrusted origin")
	}
	if allowedReleaseRedirect(cdn, []*http.Request{{URL: start}, {URL: cdn}, {URL: cdn}, {URL: cdn}}) {
		t.Fatal("accepted too many redirects")
	}
	runner := New()
	runner.HTTPClient = &http.Client{Transport: updateRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host == "github.com" {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{cdn.String()}}, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
		}
		if request.URL.Host != cdn.Host {
			t.Errorf("unexpected redirect host: %s", request.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("checksum")), Request: request}, nil
	})}
	data, err := runner.getReleaseBytes(context.Background(), start.String(), 32)
	if err != nil || string(data) != "checksum" {
		t.Fatalf("GitHub asset redirect: %q, %v", data, err)
	}
}

// updateFixture serves a release list holding release, after any others, in
// pages, and serves release by its tag or by alias. Its binary is this test
// binary, which prints identity when run as the staged CLI.
type updateFixture struct {
	tag      string
	alias    string
	binary   []byte
	identity string
	checksum string
	status   map[string]int
	release  cliRelease
	others   []cliRelease
	list     string
	server   *httptest.Server
	base     string
	requests []string
}

const fixtureReleases = "/api/v1/repos/test/s2d/releases"

func newUpdateFixture(t *testing.T) *updateFixture {
	t.Helper()
	previousOS, previousArch := updateGOOS, updateGOARCH
	updateGOOS, updateGOARCH = "linux", "amd64"
	t.Cleanup(func() { updateGOOS, updateGOARCH = previousOS, previousArch })
	// Use fixture versions independent of the current release.
	previousVersion := Version
	Version = "1.0.1"
	t.Cleanup(func() { Version = previousVersion })
	if runtime.GOOS == "windows" {
		// Windows swaps the CLI only after this process exits; these tests
		// check the immediate replacement other platforms make.
		previousReplace := updateReplace
		updateReplace = func(target, staged string) (bool, error) { return false, os.Rename(staged, target) }
		t.Cleanup(func() { updateReplace = previousReplace })
	}
	binary, err := testBinary()
	if err != nil {
		t.Fatal(err)
	}
	fixture := &updateFixture{tag: "cli-v1.0.2", binary: binary, identity: `{"version":"1.0.2"}`, status: map[string]int{}}
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.requests = append(fixture.requests, r.URL.RequestURI())
		if r.Header.Get("Authorization") != "" {
			t.Error("release request leaked S2D bearer token")
		}
		if status := fixture.status[r.URL.Path]; status != 0 {
			w.WriteHeader(status)
			return
		}
		release := fixture.release
		if release.Tag == "" {
			release.Tag = fixture.tag
		}
		if release.Assets == nil {
			release.Assets = []releaseAsset{
				{Name: "s2d-linux-amd64", URL: fixture.server.URL + "/assets/cli"},
				{Name: "SHA256SUMS", URL: fixture.server.URL + "/assets/sums"},
			}
		}
		tag, tagged := strings.CutPrefix(r.URL.Path, fixtureReleases+"/tags/")
		switch {
		case r.URL.Path == fixtureReleases && fixture.list != "":
			_, _ = io.WriteString(w, fixture.list)
		case r.URL.Path == fixtureReleases:
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
			all := append(append([]cliRelease{}, fixture.others...), release)
			start, end := min((page-1)*size, len(all)), min(page*size, len(all))
			_ = json.NewEncoder(w).Encode(all[start:end])
		case tagged && (tag == release.Tag || tag == fixture.alias):
			_ = json.NewEncoder(w).Encode(release)
		case r.URL.Path == "/assets/cli":
			_, _ = w.Write(fixture.binary)
		case r.URL.Path == "/assets/sums":
			checksum := fixture.checksum
			if checksum == "" {
				sum := sha256.Sum256(fixture.binary)
				checksum = hex.EncodeToString(sum[:]) + "  s2d-linux-amd64\n"
			}
			_, _ = io.WriteString(w, checksum)
		default:
			http.NotFound(w, r)
		}
	}))
	fixture.base = fixture.server.URL + fixtureReleases
	t.Cleanup(fixture.server.Close)
	return fixture
}

func fixtureRunner(t *testing.T, fixture *updateFixture) (*Runner, *bytes.Buffer, string) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "s2d")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeCLIOutput, fixture.identity)
	runner := New()
	output := &bytes.Buffer{}
	runner.Out = output
	runner.Err = output
	runner.UpdateExecutable = target
	return runner, output, target
}

func TestCLIUpdateJourneyAndFailures(t *testing.T) {
	ctx := context.Background()
	fixture := newUpdateFixture(t)
	runner, output, target := fixtureRunner(t, fixture)
	args := []string{"update", "--release-api", fixture.base}
	if err := runner.Run(ctx, append(args, "--check")); err != nil || !strings.Contains(output.String(), "Available: 1.0.2") {
		t.Fatalf("check: %v, %q", err, output)
	}
	old, _ := os.ReadFile(target)
	if string(old) != "old binary" {
		t.Fatal("check changed executable")
	}
	output.Reset()
	if err := runner.Run(ctx, args); err != nil || !strings.Contains(output.String(), "Updated s2d from v1.0.1 to v1.0.2") {
		t.Fatalf("update: %v, %q", err, output)
	}
	updated, _ := os.ReadFile(target)
	if !bytes.Equal(updated, fixture.binary) {
		t.Fatal("wrong installed binary")
	}
	if len(fixture.requests) < 4 {
		t.Fatalf("missing release requests: %v", fixture.requests)
	}

	for _, test := range []struct {
		name    string
		change  func(*updateFixture)
		message string
	}{
		{"bad hash", func(f *updateFixture) { f.checksum = strings.Repeat("0", 64) + "  s2d-linux-amd64\n" }, "SHA256"},
		{"wrong identity", func(f *updateFixture) { f.identity = `{"version":"9.9.9"}` }, "wrong version"},
		{"unrunnable", func(f *updateFixture) { f.binary = []byte("not executable") }, "run staged CLI"},
		{"missing asset", func(f *updateFixture) {
			f.release.Assets = []releaseAsset{{Name: "SHA256SUMS", URL: f.server.URL + "/assets/sums"}}
		}, "missing s2d"},
		{"missing sum", func(f *updateFixture) { f.checksum = "abcd  other\n" }, "missing checksum"},
		{"missing sums asset", func(f *updateFixture) {
			f.release.Assets = []releaseAsset{{Name: "s2d-linux-amd64", URL: f.server.URL + "/assets/cli"}}
		}, "missing SHA256SUMS"},
		{"sums HTTP error", func(f *updateFixture) { f.status["/assets/sums"] = 503 }, "download SHA256SUMS"},
		{"bad identity JSON", func(f *updateFixture) { f.identity = "nonsense" }, "wrong version"},
		{"http error", func(f *updateFixture) { f.status["/assets/cli"] = 503 }, "HTTP 503"},
		{"redirect", func(f *updateFixture) { f.status["/assets/cli"] = 302 }, "HTTP 302"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newUpdateFixture(t)
			test.change(f)
			r, _, path := fixtureRunner(t, f)
			err := r.Run(ctx, []string{"update", "--release-api", f.base})
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("error = %v", err)
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil || string(data) != "old binary" {
				t.Fatalf("old binary lost: %v, %q", readErr, data)
			}
		})
	}
}

func TestCLIUpdateSelectsWindowsExecutableName(t *testing.T) {
	previousOS, previousArch, previousCreateTemp := updateGOOS, updateGOARCH, updateCreateTemp
	t.Cleanup(func() { updateGOOS, updateGOARCH, updateCreateTemp = previousOS, previousArch, previousCreateTemp })
	fixture := newUpdateFixture(t)
	updateGOOS, updateGOARCH = "windows", "amd64"
	fixture.release.Assets = []releaseAsset{
		{Name: "s2d-windows-amd64.exe", URL: fixture.server.URL + "/assets/cli"},
		{Name: "SHA256SUMS", URL: fixture.server.URL + "/assets/sums"},
	}
	sum := sha256.Sum256(fixture.binary)
	fixture.checksum = hex.EncodeToString(sum[:]) + "  s2d-windows-amd64.exe\n"
	pattern := ""
	updateCreateTemp = func(dir, name string) (*os.File, error) {
		pattern = name
		return previousCreateTemp(dir, name)
	}
	runner, _, _ := fixtureRunner(t, fixture)
	if err := runner.Run(context.Background(), []string{"update", "--release-api", fixture.base}); err != nil {
		t.Fatal(err)
	}
	if pattern != ".s2d-update-*.exe" {
		t.Fatalf("Windows stage pattern = %q", pattern)
	}
}

func TestCLIUpdateMetadataAndArguments(t *testing.T) {
	previousOS := updateGOOS
	t.Cleanup(func() { updateGOOS = previousOS })
	fixture := newUpdateFixture(t)
	runner, output, _ := fixtureRunner(t, fixture)
	ctx := context.Background()
	base := []string{"update", "--release-api", fixture.base}
	for _, args := range [][]string{
		append(append([]string{}, base...), "extra"),
		append(append([]string{}, base...), "--version", "bad"),
		{"update", "--release-api", "http://example.com/releases"},
	} {
		if err := runner.Run(ctx, args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	fixture.release.Draft = true
	if err := runner.Run(ctx, base); err == nil {
		t.Fatal("accepted draft")
	}
	fixture.release.Draft = false
	fixture.release.Prerelease = true
	if err := runner.Run(ctx, base); err == nil {
		t.Fatal("accepted prerelease")
	}
	fixture.release.Prerelease = false
	fixture.tag = "v1.0.0"
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "older") {
		t.Fatalf("newest downgrade: %v", err)
	}
	fixture.alias = "cli-v1.0.2"
	if err := runner.Run(ctx, append(append([]string{}, base...), "--version", "1.0.2")); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("tag mismatch: %v", err)
	}
	fixture.alias = ""
	fixture.tag = "v1.0.1"
	output.Reset()
	if err := runner.Run(ctx, base); err != nil || !strings.Contains(output.String(), "already installed") {
		t.Fatalf("no-op: %v, %q", err, output)
	}
	fixture.status[fixtureReleases] = 404
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("missing release: %v", err)
	}
	delete(fixture.status, fixtureReleases)
	fixture.list = "{}"
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "decode release") {
		t.Fatalf("unreadable release list: %v", err)
	}
	fixture.list = ""
	fixture.tag = "not a version"
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "stable") {
		t.Fatalf("invalid release: %v", err)
	}
	fixture.tag = "v1.0.2"
	updateGOOS = "darwin"
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "no CLI release") {
		t.Fatalf("unsupported OS: %v", err)
	}
	updateGOOS = "linux"
	previousVersion := Version
	Version = "invalid"
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "current CLI version") {
		t.Fatalf("invalid current version: %v", err)
	}
	Version = previousVersion
	if err := runner.Run(ctx, append(append([]string{}, base...), "--not-a-flag")); err == nil {
		t.Fatal("accepted unknown flag")
	}
}

func TestSelectCLIRelease(t *testing.T) {
	cli := []releaseAsset{{Name: "s2d-linux-amd64"}}
	server := []releaseAsset{{Name: "compose.yaml"}}
	mixed := []cliRelease{
		{Tag: "v0.1.0", Assets: append(append([]releaseAsset{}, cli...), server...)},
		{Tag: "cli-v0.1.2"},
		{Tag: "v0.3.0", Assets: server},
		{Tag: "cli-v0.1.1"},
		{Tag: "cli-v0.1.4", Draft: true},
		{Tag: "cli-v0.1.5", Prerelease: true},
		{Tag: "cli-0.1.6"},
		{Tag: "cli-v0.01.7"},
		{Tag: "vv0.1.8", Assets: cli},
		{Tag: "0.1.9", Assets: cli},
	}
	for _, check := range []struct {
		want     string
		releases []cliRelease
	}{
		{"cli-v0.1.2", mixed},
		{"cli-v0.1.1", []cliRelease{{Tag: "cli-v0.1.1"}, {Tag: "v0.1.1", Assets: cli}}},
		{"cli-v0.1.1", []cliRelease{{Tag: "v0.1.1", Assets: cli}, {Tag: "cli-v0.1.1"}}},
		{"v0.1.1", []cliRelease{{Tag: "v0.1.1", Assets: cli}, {Tag: "v0.1.0", Assets: cli}}},
		{"", mixed[4:]},
		{"", []cliRelease{{Tag: "v0.3.0", Assets: server}}},
		{"", nil},
	} {
		release, ok := selectCLIRelease(check.releases, "s2d-linux-amd64")
		if release.Tag != check.want || ok != (check.want != "") {
			t.Fatalf("selected %q, %v; want %q from %+v", release.Tag, ok, check.want, check.releases)
		}
	}
}

func TestCLIUpdateReadsEveryReleasePage(t *testing.T) {
	ctx := context.Background()
	fixture := newUpdateFixture(t)
	for index := 0; index < 150; index++ {
		fixture.others = append(fixture.others, cliRelease{Tag: fmt.Sprintf("v2.%d.0", index), Assets: []releaseAsset{{Name: "compose.yaml"}}})
	}
	runner, output, _ := fixtureRunner(t, fixture)
	if err := runner.Run(ctx, []string{"update", "--check", "--release-api", fixture.base}); err != nil || !strings.Contains(output.String(), "Available: 1.0.2") {
		t.Fatalf("check across pages: %v, %q", err, output)
	}
	if got, want := strings.Join(fixture.requests, " "), fixtureReleases+"?per_page=100&page=1 "+fixtureReleases+"?per_page=100&page=2"; got != want {
		t.Fatalf("requests = %s", got)
	}
	// Reading stops after ten full pages.
	fixture.others, fixture.requests = make([]cliRelease, 1000), nil
	if err := runner.Run(ctx, []string{"update", "--check", "--release-api", fixture.base}); err == nil || !strings.Contains(err.Error(), "no stable CLI release") || len(fixture.requests) != maxReleaseListPages {
		t.Fatalf("unbounded list: %v after %d requests", err, len(fixture.requests))
	}
}

func TestCLIUpdatePinnedVersionTagForms(t *testing.T) {
	ctx := context.Background()
	fixture := newUpdateFixture(t)
	runner, output, _ := fixtureRunner(t, fixture)
	if err := runner.Run(ctx, []string{"update", "--check", "--version", "v1.0.2", "--release-api", fixture.base}); err != nil || !strings.Contains(output.String(), "Available: 1.0.2") || fixture.requests[0] != fixtureReleases+"/tags/cli-v1.0.2" || len(fixture.requests) != 1 {
		t.Fatalf("CLI tag: %v, %q, %v", err, output, fixture.requests)
	}
	// Releases from before the split carry the CLI under vX.Y.Z.
	fixture = newUpdateFixture(t)
	fixture.tag = "v1.0.2"
	runner, output, target := fixtureRunner(t, fixture)
	if err := runner.Run(ctx, []string{"update", "--version", "1.0.2", "--release-api", fixture.base}); err != nil || !strings.Contains(output.String(), "Updated s2d from v1.0.1 to v1.0.2") {
		t.Fatalf("server-tagged CLI: %v, %q", err, output)
	}
	if installed, _ := os.ReadFile(target); !bytes.Equal(installed, fixture.binary) || strings.Join(fixture.requests[:2], " ") != fixtureReleases+"/tags/cli-v1.0.2 "+fixtureReleases+"/tags/v1.0.2" {
		t.Fatalf("server-tagged CLI install: %v", fixture.requests)
	}
	for _, check := range []struct {
		name, version, want string
		change              func(*updateFixture)
	}{
		{"unpublished", "1.0.9", "no CLI release 1.0.9 is published", func(*updateFixture) {}},
		{"server release", "1.0.2", "no CLI release 1.0.2 is published", func(f *updateFixture) {
			f.tag, f.release.Assets = "v1.0.2", []releaseAsset{{Name: "compose.yaml"}}
		}},
		{"prerelease", "1.0.2", "not a stable s2d version", func(f *updateFixture) { f.release.Prerelease = true }},
		{"CLI tag failure", "1.0.2", "HTTP 503", func(f *updateFixture) { f.status[fixtureReleases+"/tags/cli-v1.0.2"] = 503 }},
		{"server tag failure", "1.0.9", "HTTP 503", func(f *updateFixture) { f.status[fixtureReleases+"/tags/v1.0.9"] = 503 }},
	} {
		t.Run(check.name, func(t *testing.T) {
			f := newUpdateFixture(t)
			check.change(f)
			r, _, path := fixtureRunner(t, f)
			if err := r.Run(ctx, []string{"update", "--version", check.version, "--release-api", f.base}); err == nil || !strings.Contains(err.Error(), check.want) {
				t.Fatalf("error = %v, want %q", err, check.want)
			}
			if data, _ := os.ReadFile(path); string(data) != "old binary" {
				t.Fatal("a failed pinned update changed the installed CLI")
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCLIUpdateLocalFailures(t *testing.T) {
	fixture := newUpdateFixture(t)
	base := []string{"update", "--release-api", fixture.base}
	ctx := context.Background()
	oldExecutable, oldCreateTemp, oldChmod, oldClose, oldReplace := updateExecutable, updateCreateTemp, updateChmod, updateClose, updateReplace
	t.Cleanup(func() {
		updateExecutable, updateCreateTemp, updateChmod, updateClose, updateReplace = oldExecutable, oldCreateTemp, oldChmod, oldClose, oldReplace
	})

	check := func(name, wanted string, configure func(*Runner)) {
		t.Run(name, func(t *testing.T) {
			updateExecutable, updateCreateTemp, updateChmod, updateClose, updateReplace = oldExecutable, oldCreateTemp, oldChmod, oldClose, oldReplace
			runner, _, target := fixtureRunner(t, fixture)
			configure(runner)
			err := runner.Run(ctx, base)
			if err == nil || !strings.Contains(err.Error(), wanted) {
				t.Fatalf("error = %v, want %s", err, wanted)
			}
			data, readErr := os.ReadFile(target)
			if readErr != nil || string(data) != "old binary" {
				t.Fatalf("old binary lost: %v, %q", readErr, data)
			}
		})
	}
	check("lookup", "locate installed CLI", func(r *Runner) {
		r.UpdateExecutable = ""
		updateExecutable = func() (string, error) { return "", errors.New("lookup failed") }
	})
	check("symlink", "resolve installed CLI", func(r *Runner) { r.UpdateExecutable = filepath.Join(t.TempDir(), "missing") })
	check("create temp", "stage beside installed CLI", func(r *Runner) {
		updateCreateTemp = func(string, string) (*os.File, error) { return nil, errors.New("disk failed") }
	})
	check("chmod", "make staged CLI executable", func(r *Runner) { updateChmod = func(*os.File, os.FileMode) error { return errors.New("chmod failed") } })
	check("close", "close staged CLI", func(r *Runner) { updateClose = func(*os.File) error { return errors.New("close failed") } })
	check("replace", "replace installed CLI", func(r *Runner) {
		updateReplace = func(string, string) (bool, error) { return false, errors.New("replace failed") }
	})
	updateExecutable, updateCreateTemp, updateChmod, updateClose, updateReplace = oldExecutable, oldCreateTemp, oldChmod, oldClose, oldReplace
	runner, output, target := fixtureRunner(t, fixture)
	updateExecutable = func() (string, error) { return target, nil }
	runner.UpdateExecutable = ""
	if err := runner.Run(ctx, base); err != nil {
		t.Fatalf("executable lookup: %v", err)
	}
	updateExecutable = oldExecutable
	updateReplace = func(string, string) (bool, error) { return true, nil }
	runner, output, _ = fixtureRunner(t, fixture)
	if err := runner.Run(ctx, base); err != nil || !strings.Contains(output.String(), "replacement will finish") {
		t.Fatalf("deferred replacement: %v, %q", err, output)
	}
	updateReplace = oldReplace

	for _, suffix := range [][]string{{"--check"}, {"--version", "1.0.1"}} {
		f := newUpdateFixture(t)
		if len(suffix) == 2 {
			f.tag = "v1.0.1"
		}
		r, _, _ := fixtureRunner(t, f)
		r.Out = failingWriter{}
		if err := r.Run(ctx, append([]string{"update", "--release-api", f.base}, suffix...)); err == nil || !strings.Contains(err.Error(), "write failed") {
			t.Fatalf("output failure: %v", err)
		}
	}
	runner, _, _ = fixtureRunner(t, fixture)
	runner.Out = failingWriter{}
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("success output failure: %v", err)
	}
	updateReplace = func(string, string) (bool, error) { return true, nil }
	runner, _, _ = fixtureRunner(t, fixture)
	runner.Out = failingWriter{}
	if err := runner.Run(ctx, base); err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("deferred output failure: %v", err)
	}
}

func TestReleaseTransportLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/large":
			_, _ = w.Write(bytes.Repeat([]byte("x"), 100))
		case "/bad":
			_, _ = io.WriteString(w, "not json")
		case "/redirect":
			http.Redirect(w, r, "/large", http.StatusFound)
		default:
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	runner := New()
	if _, err := runner.getReleaseBytes(context.Background(), server.URL+"/large", 10); err == nil {
		t.Fatal("accepted oversized response")
	}
	if err := runner.getReleaseJSON(context.Background(), server.URL+"/bad", maxReleaseMetadata, &cliRelease{}); err == nil {
		t.Fatal("accepted malformed JSON")
	}
	if _, err := runner.getReleaseBytes(context.Background(), server.URL+"/missing", 10); err == nil {
		t.Fatal("accepted server failure")
	}
	hash := sha256.Sum256([]byte("different"))
	if err := runner.downloadReleaseBinary(context.Background(), server.URL+"/large", io.Discard, hash); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("hash failure: %v", err)
	}
	if err := runner.downloadReleaseBinary(context.Background(), server.URL+"/missing", io.Discard, hash); err == nil {
		t.Fatal("accepted missing binary")
	}
	if err := runner.downloadReleaseBinary(context.Background(), server.URL+"/bad", failingWriter{}, hash); err == nil || !strings.Contains(err.Error(), "write staged") {
		t.Fatalf("write failure: %v", err)
	}
	if err := runner.downloadReleaseBinary(context.Background(), server.URL+"/redirect", io.Discard, hash); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("redirect failure: %v", err)
	}
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	defer empty.Close()
	if err := runner.downloadReleaseBinary(context.Background(), empty.URL, io.Discard, hash); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty binary: %v", err)
	}
	if _, err := runner.releaseResponse(context.Background(), "://invalid"); err == nil {
		t.Fatal("accepted invalid request URL")
	}
	if _, err := runner.getReleaseBytes(context.Background(), "http://127.0.0.1:1/none", 10); err == nil {
		t.Fatal("accepted connection failure")
	}
	runner.HTTPClient = &http.Client{Transport: updateRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(failingReader{})}, nil
	})}
	if _, err := runner.getReleaseBytes(context.Background(), server.URL+"/bad", 10); err == nil || !strings.Contains(err.Error(), "read failed") {
		t.Fatalf("body read failure: %v", err)
	}
}

type updateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f updateRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
