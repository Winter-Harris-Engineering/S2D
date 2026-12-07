// Package releases reads S2D releases from a repository on GitHub.com, GHE.com,
// or GitHub Enterprise Server. The server's update check and the host update
// script both read releases through it.
package releases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

const (
	maxMetadataBytes = 1 << 20
	maxAssetBytes    = 1 << 20
	maxRedirects     = 5
)

var (
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	assetPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	errSource    = errors.New("enter a repository URL such as https://github.com/owner/repo")
)

// Source is a repository that publishes S2D releases.
type Source struct {
	// Repository is the canonical https://host/owner/repo address.
	Repository string
	// Origin is the repository's scheme and host. It scopes a saved token.
	Origin string
	// API is the repository's REST API address.
	API string
}

// ParseSource accepts an HTTPS repository URL on GitHub.com, GHE.com, or GitHub
// Enterprise Server, or owner/repo for GitHub.com.
func ParseSource(raw string) (Source, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://github.com/" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
		return Source{}, errSource
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) != 2 {
		return Source{}, errSource
	}
	owner, repo := segments[0], strings.TrimSuffix(segments[1], ".git")
	if !ownerPattern.MatchString(owner) || !repoPattern.MatchString(repo) || repo == "." || repo == ".." {
		return Source{}, errSource
	}
	host := strings.ToLower(parsed.Host)
	if host == "www.github.com" {
		host = "github.com"
	}
	origin := "https://" + host
	var api string
	switch {
	case host == "github.com":
		api = "https://api.github.com"
	case strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".ghe.com"):
		api = "https://api." + host
	default:
		if _, api, err = appauth.GitHubOrigin("enterprise", origin); err != nil {
			return Source{}, errSource
		}
	}
	return Source{Repository: origin + "/" + owner + "/" + repo, Origin: origin, API: api + "/repos/" + owner + "/" + repo}, nil
}

// TokenContext binds an encrypted access token to the host it was saved for.
func TokenContext(source Source) string {
	return "release-token:" + source.Origin
}

// ParseVersion validates a stable X.Y.Z release version with an optional v.
func ParseVersion(value string) (string, error) {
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

// CompareVersions orders two versions accepted by ParseVersion.
func CompareVersions(left, right string) int {
	leftParts, rightParts := strings.Split(left, "."), strings.Split(right, ".")
	for index := 0; index < 3 && index < len(leftParts) && index < len(rightParts); index++ {
		leftNumber, _ := strconv.ParseUint(leftParts[index], 10, 32)
		rightNumber, _ := strconv.ParseUint(rightParts[index], 10, 32)
		if leftNumber != rightNumber {
			if leftNumber < rightNumber {
				return -1
			}
			return 1
		}
	}
	return 0
}

// HTTPClient follows only HTTPS redirects, such as GitHub's signed asset links.
// The standard client already drops the Authorization header when a redirect
// leaves the API host.
func HTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if request.URL.Scheme != "https" || len(via) >= maxRedirects {
			return errors.New("the release source redirected to an unsupported address")
		}
		return nil
	}}
}

// Release is a stable release published by a Source.
type Release struct {
	Version string
	// URL is the release page, or empty when it is not on the source's host.
	URL    string
	assets []asset
}

type asset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Client reads releases, with Token for a private repository.
type Client struct {
	HTTP  *http.Client
	Token string
}

// Open prepares a client for the configured repository, decrypting its saved
// access token with the server key at keyPath.
func Open(settings core.UpdateSettings, keyPath string, httpClient *http.Client) (Source, Client, error) {
	source, err := ParseSource(settings.Repository)
	if err != nil {
		return Source{}, Client{}, err
	}
	client := Client{HTTP: httpClient}
	if len(settings.Token) > 0 {
		client.Token, err = appauth.DecryptSSOSecret(keyPath, settings.Token, TokenContext(source))
		if err != nil {
			return Source{}, Client{}, errors.New("the saved access token cannot be read; save it again")
		}
	}
	return source, client, nil
}

// Latest returns the newest stable release.
func (c Client) Latest(ctx context.Context, source Source) (Release, error) {
	return c.release(ctx, source, source.API+"/releases/latest")
}

// Tagged returns the release tagged vVERSION.
func (c Client) Tagged(ctx context.Context, source Source, version string) (Release, error) {
	version, err := ParseVersion(version)
	if err != nil {
		return Release{}, err
	}
	release, err := c.release(ctx, source, source.API+"/releases/tags/v"+version)
	if err == nil && release.Version != version {
		return Release{}, fmt.Errorf("the release tagged v%s reports version %s", version, release.Version)
	}
	return release, err
}

func (c Client) release(ctx context.Context, source Source, endpoint string) (Release, error) {
	body, err := c.get(ctx, endpoint, "application/vnd.github+json", maxMetadataBytes)
	if err != nil {
		return Release{}, err
	}
	var payload struct {
		Tag        string  `json:"tag_name"`
		Draft      bool    `json:"draft"`
		Prerelease bool    `json:"prerelease"`
		Page       string  `json:"html_url"`
		Assets     []asset `json:"assets"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Release{}, errors.New("the release source returned an unreadable release")
	}
	version, err := ParseVersion(payload.Tag)
	if err != nil || payload.Draft || payload.Prerelease {
		return Release{}, fmt.Errorf("release %q is not a stable S2D version", payload.Tag)
	}
	release := Release{Version: version, assets: payload.Assets}
	if strings.HasPrefix(payload.Page, source.Origin+"/") {
		release.URL = payload.Page
	}
	return release, nil
}

// Asset downloads a release asset through the repository API, which serves
// private repositories as well as public ones.
func (c Client) Asset(ctx context.Context, source Source, release Release, name string) ([]byte, error) {
	if !assetPattern.MatchString(name) {
		return nil, fmt.Errorf("invalid release asset name %q", name)
	}
	for _, item := range release.assets {
		if item.Name != name {
			continue
		}
		// The token goes only to the configured repository's own API.
		if !strings.HasPrefix(item.URL, source.API+"/releases/assets/") {
			return nil, fmt.Errorf("release asset %s is not served by the release source", name)
		}
		return c.get(ctx, item.URL, "application/octet-stream", maxAssetBytes)
	}
	return nil, fmt.Errorf("release %s has no %s asset", release.Version, name)
}

func (c Client) get(ctx context.Context, endpoint, accept string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("the release source returned an invalid address")
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "s2d/"+core.Version)
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("the release source could not be reached: %w", err)
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusOK:
	case response.StatusCode == http.StatusNotFound:
		return nil, errors.New("the release source has no matching release; check the repository, and save an access token if it is private")
	case response.StatusCode == http.StatusTooManyRequests || (response.StatusCode == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0"):
		return nil, errors.New("the release source's API rate limit was reached; try again later")
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return nil, errors.New("the release source rejected the request; check the access token")
	default:
		return nil, fmt.Errorf("the release source returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, errors.New("the release source response could not be read")
	}
	if int64(len(body)) > limit {
		return nil, errors.New("the release source response is too large")
	}
	return body, nil
}
