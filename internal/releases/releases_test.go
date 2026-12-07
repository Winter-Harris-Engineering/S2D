package releases

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

func TestParseSource(t *testing.T) {
	valid := []struct{ raw, repository, api string }{
		{"https://github.com/Winter-Harris-Engineering/S2D", "https://github.com/Winter-Harris-Engineering/S2D", "https://api.github.com/repos/Winter-Harris-Engineering/S2D"},
		{" https://GitHub.com/owner/repo.git/ ", "https://github.com/owner/repo", "https://api.github.com/repos/owner/repo"},
		{"owner/repo", "https://github.com/owner/repo", "https://api.github.com/repos/owner/repo"},
		{"https://www.github.com/owner/repo", "https://github.com/owner/repo", "https://api.github.com/repos/owner/repo"},
		{"https://ghes.example.com:8443/team/s2d", "https://ghes.example.com:8443/team/s2d", "https://ghes.example.com:8443/api/v3/repos/team/s2d"},
		{"https://octocorp.ghe.com/team/s2d", "https://octocorp.ghe.com/team/s2d", "https://api.octocorp.ghe.com/repos/team/s2d"},
	}
	for _, test := range valid {
		source, err := ParseSource(test.raw)
		if err != nil || source.Repository != test.repository || source.API != test.api {
			t.Fatalf("ParseSource(%q) = %+v, %v", test.raw, source, err)
		}
	}
	if source, _ := ParseSource("https://ghes.example.com/team/s2d"); TokenContext(source) != "release-token:https://ghes.example.com" {
		t.Fatalf("token context = %q", TokenContext(source))
	}
	for _, raw := range []string{"", "owner", "http://github.com/owner/repo", "https://github.com/owner/repo/releases", "https://github.com/owner/repo?tab=1",
		"https://github.com/owner/repo#top", "https://user@github.com/owner/repo", "https://github.com/-owner/repo", "https://github.com/owner/..",
		"https://api.github.com/owner/repo", "https://exa mple.com/owner/repo", "https:owner/repo", "https:///owner/repo"} {
		if _, err := ParseSource(raw); err == nil {
			t.Fatalf("ParseSource(%q) accepted an invalid repository", raw)
		}
	}
}

func TestVersions(t *testing.T) {
	if version, err := ParseVersion("v0.10.2"); err != nil || version != "0.10.2" {
		t.Fatalf("ParseVersion = %q, %v", version, err)
	}
	for _, value := range []string{"1.2", "1.02.3", "1.2.x", "1.2.3-beta"} {
		if _, err := ParseVersion(value); err == nil {
			t.Fatalf("ParseVersion(%q) accepted an unstable version", value)
		}
	}
	if CompareVersions("0.10.0", "0.9.9") != 1 || CompareVersions("0.1.0", "0.1.1") != -1 || CompareVersions("1.2.3", "1.2.3") != 0 {
		t.Fatal("versions compared incorrectly")
	}
}

func TestHTTPClientRedirectPolicy(t *testing.T) {
	check := HTTPClient().CheckRedirect
	secure, _ := http.NewRequest(http.MethodGet, "https://objects.example/asset", nil)
	insecure, _ := http.NewRequest(http.MethodGet, "http://objects.example/asset", nil)
	if check(secure, make([]*http.Request, 1)) != nil {
		t.Fatal("an HTTPS redirect was refused")
	}
	if check(insecure, make([]*http.Request, 1)) == nil || check(secure, make([]*http.Request, maxRedirects)) == nil {
		t.Fatal("an HTTP or excessive redirect was followed")
	}
}

// githubFixture serves the GitHub Enterprise Server release API for team/s2d.
func githubFixture(t *testing.T, handler http.HandlerFunc) (Source, Client) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	source, err := ParseSource(server.URL + "/team/s2d")
	if err != nil {
		t.Fatal(err)
	}
	client := HTTPClient()
	client.Transport = server.Client().Transport
	return source, Client{HTTP: client, Token: "private-token"}
}

func releaseJSON(source Source, tag, assetURL string) string {
	return fmt.Sprintf(`{"tag_name":%q,"html_url":%q,"assets":[{"name":"compose.yaml","url":%q}]}`, tag, source.Repository+"/releases/tag/"+tag, assetURL)
}

func TestClientReadsReleasesAndAssets(t *testing.T) {
	var source Source
	source, client := githubFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-token" || r.Header.Get("User-Agent") != "s2d/"+core.Version {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v3/repos/team/s2d/releases":
			fmt.Fprintf(w, "[%s]", releaseJSON(source, "v0.2.0", source.API+"/releases/assets/7"))
		case "/api/v3/repos/team/s2d/releases/tags/v0.2.0":
			fmt.Fprint(w, releaseJSON(source, "v0.2.0", source.API+"/releases/assets/7"))
		case "/api/v3/repos/team/s2d/releases/assets/7":
			http.Redirect(w, r, "/signed/compose.yaml", http.StatusFound)
		case "/signed/compose.yaml":
			if r.Header.Get("Accept") != "application/octet-stream" {
				http.Error(w, "wrong media type", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, "services: {}\n")
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	newest, err := client.Newest(ctx, source)
	if err != nil || newest.Version != "0.2.0" || newest.URL != source.Repository+"/releases/tag/v0.2.0" {
		t.Fatalf("newest = %+v, %v", newest, err)
	}
	tagged, err := client.Tagged(ctx, source, "0.2.0")
	if err != nil || tagged.Version != "0.2.0" {
		t.Fatalf("tagged = %+v, %v", tagged, err)
	}
	compose, err := client.Asset(ctx, source, tagged, "compose.yaml")
	if err != nil || string(compose) != "services: {}\n" {
		t.Fatalf("asset = %q, %v", compose, err)
	}
	if _, err := client.Tagged(ctx, source, "latest"); err == nil {
		t.Fatal("an invalid version was requested")
	}
	for name, want := range map[string]string{"../compose.yaml": "invalid release asset name", "update-s2d.sh": "has no update-s2d.sh asset"} {
		if _, err := client.Asset(ctx, source, tagged, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("asset %q error = %v", name, err)
		}
	}
	for _, assetURL := range []string{"https://attacker.example/releases/assets/7", source.API + "/releases/assets/%zz"} {
		foreign := Release{Version: "0.2.0", assets: []asset{{Name: "compose.yaml", URL: assetURL}}}
		if _, err := client.Asset(ctx, source, foreign, "compose.yaml"); err == nil {
			t.Fatalf("asset at %q was downloaded", assetURL)
		}
	}
}

func TestClientRejectsUnusableReleases(t *testing.T) {
	responses := map[string]string{
		"/draft":       `{"tag_name":"v0.2.0","draft":true}`,
		"/prerelease":  `{"tag_name":"v0.2.0","prerelease":true}`,
		"/unstable":    `{"tag_name":"v0.2.0-rc1"}`,
		"/unreadable":  `{"tag_name":`,
		"/foreign":     `{"tag_name":"v0.3.0","html_url":"javascript:alert(1)"}`,
		"/tags/v0.2.0": `{"tag_name":"v0.3.0"}`,
	}
	source, client := githubFixture(t, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/api/v3/repos/team/s2d/releases")
		switch name {
		case "/missing":
			http.NotFound(w, r)
		case "/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "/rate-limited":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		case "/throttled":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/broken":
			w.WriteHeader(http.StatusBadGateway)
		case "/large":
			fmt.Fprint(w, strings.Repeat(" ", maxMetadataBytes+1))
		case "/truncated":
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "{")
		default:
			fmt.Fprint(w, responses[name])
		}
	})
	ctx := context.Background()
	for name, want := range map[string]string{
		"/draft": "not a stable", "/prerelease": "not a stable", "/unstable": "not a stable", "/unreadable": "unreadable",
		"/missing": "no matching release", "/unauthorized": "check the access token", "/forbidden": "check the access token",
		"/rate-limited": "rate limit", "/throttled": "rate limit", "/broken": "HTTP 502", "/large": "too large", "/truncated": "could not be read",
	} {
		if _, err := client.release(ctx, source, source.API+"/releases"+name); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s error = %v, want %q", name, err, want)
		}
	}
	if release, err := client.release(ctx, source, source.API+"/releases/foreign"); err != nil || release.URL != "" {
		t.Fatalf("a release page on another host was kept: %+v, %v", release, err)
	}
	if _, err := client.Tagged(ctx, source, "0.2.0"); err == nil || !strings.Contains(err.Error(), "reports version 0.3.0") {
		t.Fatalf("mismatched tag error = %v", err)
	}
	offline := Client{HTTP: HTTPClient()}
	if _, err := offline.Newest(ctx, Source{API: "https://127.0.0.1:1/repos/team/s2d"}); err == nil || !strings.Contains(err.Error(), "could not be reached") {
		t.Fatalf("unreachable source error = %v", err)
	}
}

func TestNewestServerIgnoresOtherReleases(t *testing.T) {
	compose := []asset{{Name: "compose.yaml"}}
	cli := []asset{{Name: "s2d-linux-amd64"}, {Name: "SHA256SUMS"}}
	items := []payload{
		{Tag: "v0.1.0", Assets: append(append([]asset{}, cli...), compose...)},
		{Tag: "v0.2.0", Assets: compose},
		{Tag: "v0.10.0", Assets: compose},
		{Tag: "cli-v9.0.0", Assets: append(append([]asset{}, cli...), compose...)},
		{Tag: "v9.1.0", Assets: cli},
		{Tag: "v9.2.0", Assets: compose, Draft: true},
		{Tag: "v9.3.0", Assets: compose, Prerelease: true},
		{Tag: "9.4.0", Assets: compose},
		{Tag: "v9.05.0", Assets: compose},
		{Tag: "v9.6.0-rc1", Assets: compose},
		{Tag: "v0.9.0", Assets: compose},
	}
	if newest, version := newestServer(items); version != "0.10.0" || newest.Tag != "v0.10.0" {
		t.Fatalf("newest server release = %q (%s)", version, newest.Tag)
	}
	if _, version := newestServer(items[3:8]); version != "" {
		t.Fatalf("a CLI, draft, prerelease, or untagged release was selected: %s", version)
	}
}

func TestNewestReadsEveryPage(t *testing.T) {
	var source Source
	pages := map[string]int{}
	page := func(count int, last string) string {
		items := make([]string, 0, count)
		for index := 0; index < count; index++ {
			items = append(items, fmt.Sprintf(`{"tag_name":"cli-v1.%d.0","assets":[{"name":"s2d-linux-amd64"}]}`, index))
		}
		if last != "" {
			items[count-1] = last
		}
		return "[" + strings.Join(items, ",") + "]"
	}
	source, client := githubFixture(t, func(w http.ResponseWriter, r *http.Request) {
		repository := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v3/repos/team/"), "/releases")
		if r.URL.Query().Get("per_page") != "100" {
			http.Error(w, "unexpected page size", http.StatusBadRequest)
			return
		}
		number := r.URL.Query().Get("page")
		pages[repository]++
		switch {
		case repository == "s2d" && number == "1":
			fmt.Fprint(w, page(100, releaseJSON(source, "v0.1.0", source.API+"/releases/assets/1")))
		case repository == "s2d" && number == "2":
			fmt.Fprint(w, page(3, releaseJSON(source, "v0.2.0", source.API+"/releases/assets/2")))
		case repository == "endless":
			fmt.Fprint(w, page(100, ""))
		case repository == "empty":
			fmt.Fprint(w, "[]")
		case repository == "unreadable":
			fmt.Fprint(w, `{"tag_name":"v1.0.0"}`)
		case repository == "failing" && number == "2":
			w.WriteHeader(http.StatusBadGateway)
		case repository == "failing":
			fmt.Fprint(w, page(100, ""))
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	newest, err := client.Newest(ctx, source)
	if err != nil || newest.Version != "0.2.0" || pages["s2d"] != 2 {
		t.Fatalf("newest = %+v, %v after %d pages", newest, err, pages["s2d"])
	}
	at := func(repository string) Source {
		moved := source
		moved.API = strings.TrimSuffix(source.API, "/s2d") + "/" + repository
		return moved
	}
	if _, err := client.Newest(ctx, at("endless")); err == nil || !strings.Contains(err.Error(), "no stable S2D server release") || pages["endless"] != maxListPages {
		t.Fatalf("endless list = %v after %d pages", err, pages["endless"])
	}
	for repository, want := range map[string]string{"empty": "no stable S2D server release", "unreadable": "unreadable release list", "failing": "HTTP 502"} {
		if _, err := client.Newest(ctx, at(repository)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s error = %v, want %q", repository, err, want)
		}
	}
}

func TestOpenDecryptsTheSavedToken(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "s2d.db.sso-key")
	source, _ := ParseSource("https://ghes.example.com/team/s2d")
	encrypted, err := appauth.EncryptSSOSecret(keyPath, "private-token", TokenContext(source))
	if err != nil {
		t.Fatal(err)
	}
	settings := core.UpdateSettings{Repository: source.Repository, Token: encrypted}
	opened, client, err := Open(settings, keyPath, HTTPClient())
	if err != nil || opened != source || client.Token != "private-token" || client.HTTP == nil {
		t.Fatalf("open = %+v, %+v, %v", opened, client, err)
	}
	if _, client, err := Open(core.UpdateSettings{Repository: core.DefaultReleaseRepository}, keyPath, HTTPClient()); err != nil || client.Token != "" {
		t.Fatalf("public source = %+v, %v", client, err)
	}
	moved := settings
	moved.Repository = "https://other.example.com/team/s2d"
	if _, _, err := Open(moved, keyPath, HTTPClient()); err == nil || !strings.Contains(err.Error(), "save it again") {
		t.Fatalf("a token was sent to another host: %v", err)
	}
	if _, _, err := Open(core.UpdateSettings{Repository: "not a repository"}, keyPath, HTTPClient()); err == nil {
		t.Fatal("an invalid repository was opened")
	}
}
