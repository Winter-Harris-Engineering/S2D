package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/oauth2"
	"s2d/internal/core"
)

var ErrGitHubProfile = errors.New("GitHub must supply a verified primary email and a name")

type GitHubClient struct {
	OAuth  oauth2.Config
	APIURL string
	Issuer string
}

func GitHubOrigin(mode, enterpriseURL string) (string, string, error) {
	if mode == "public" {
		if enterpriseURL != "" {
			return "", "", errors.New("GitHub.com does not use an enterprise URL")
		}
		return "https://github.com", "https://api.github.com", nil
	}
	if mode != "enterprise" {
		return "", "", errors.New("unsupported GitHub mode")
	}
	u, err := url.Parse(enterpriseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" || strings.ContainsAny(u.Host, "\\ ") {
		return "", "", errors.New("GitHub Enterprise Server URL must be an HTTPS origin")
	}
	origin := "https://" + strings.ToLower(u.Host)
	if origin == "https://github.com" || origin == "https://api.github.com" {
		return "", "", errors.New("select GitHub.com for the public service")
	}
	return origin, origin + "/api/v3", nil
}

func NewGitHubClient(cfg core.GitHubConfiguration, secret, redirectURI string) (*GitHubClient, error) {
	origin, apiURL, err := GitHubOrigin(cfg.Mode, cfg.EnterpriseURL)
	if err != nil {
		return nil, err
	}
	return &GitHubClient{Issuer: origin, APIURL: apiURL, OAuth: oauth2.Config{
		ClientID: cfg.ClientID, ClientSecret: secret, RedirectURL: redirectURI,
		Endpoint: oauth2.Endpoint{AuthURL: origin + "/login/oauth/authorize", TokenURL: origin + "/login/oauth/access_token", AuthStyle: oauth2.AuthStyleInParams},
		Scopes:   []string{"read:user", "user:email"},
	}}, nil
}

func githubJSON(ctx context.Context, client *http.Client, endpoint, accessToken string, output any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("GitHub profile request failed")
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("GitHub profile request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("GitHub profile request failed")
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if err = decoder.Decode(output); err != nil {
		return errors.New("GitHub profile response was invalid")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return errors.New("GitHub profile response was invalid")
	}
	return nil
}

func (g *GitHubClient) Authenticate(ctx context.Context, httpClient *http.Client, code, verifier string) (core.SSOIdentity, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)
	token, err := g.OAuth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || token.AccessToken == "" || !strings.EqualFold(token.TokenType, "bearer") {
		return core.SSOIdentity{}, errors.New("GitHub code exchange failed")
	}
	var profile struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err = githubJSON(ctx, httpClient, g.APIURL+"/user", token.AccessToken, &profile); err != nil {
		return core.SSOIdentity{}, err
	}
	if profile.ID <= 0 || strings.TrimSpace(profile.Login) == "" {
		return core.SSOIdentity{}, ErrGitHubProfile
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err = githubJSON(ctx, httpClient, g.APIURL+"/user/emails", token.AccessToken, &emails); err != nil {
		return core.SSOIdentity{}, err
	}
	var email string
	for _, item := range emails {
		if item.Primary && item.Verified {
			email = strings.ToLower(strings.TrimSpace(item.Email))
			break
		}
	}
	name := strings.TrimSpace(profile.Name)
	if name == "" {
		name = strings.TrimSpace(profile.Login)
	}
	address, parseErr := mail.ParseAddress(email)
	if parseErr != nil || address.Address != email || len(email) > 254 || len(name) < 2 || len(name) > 120 {
		return core.SSOIdentity{}, ErrGitHubProfile
	}
	return core.SSOIdentity{Issuer: g.Issuer, Subject: strconv.FormatInt(profile.ID, 10), Name: name, Email: email}, nil
}
