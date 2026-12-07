package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"s2d/internal/core"
)

var ErrSSOProfile = errors.New("Microsoft must supply a name and email address")

var entraNow = time.Now

type EntraClient struct {
	OAuth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	tenantID string
}

// EntraIssuer only accepts known Azure clouds; administrators cannot supply
// arbitrary discovery URLs. An omitted cloud preserves legacy public settings.
func EntraIssuer(cloud core.AzureCloud, tenantID string) (string, error) {
	var host string
	switch cloud {
	case "", core.AzurePublic:
		host = "login.microsoftonline.com"
	case core.AzureUSGovernment:
		host = "login.microsoftonline.us"
	case core.AzureChina:
		host = "login.partner.microsoftonline.cn"
	default:
		return "", errors.New("unsupported Azure cloud")
	}
	return "https://" + host + "/" + tenantID + "/v2.0", nil
}

func NewEntraClient(ctx context.Context, cfg core.SSOConfiguration, secret, redirectURI string, client *http.Client) (*EntraClient, error) {
	issuer, err := EntraIssuer(cfg.Cloud, cfg.TenantID)
	if err != nil {
		return nil, err
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, client), issuer)
	if err != nil {
		return nil, errors.New("Microsoft provider discovery failed")
	}
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	// Provider.Verifier retains the discovery HTTP client for background JWKS
	// fetches. Its timeout still applies after the discovery context is canceled.
	return &EntraClient{
		OAuth:    oauth2.Config{ClientID: cfg.ClientID, ClientSecret: secret, RedirectURL: redirectURI, Endpoint: endpoint, Scopes: []string{"openid", "profile", "email"}},
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256}, Now: entraNow}),
		tenantID: cfg.TenantID,
	}, nil
}

func (client *EntraClient) Authenticate(ctx context.Context, httpClient *http.Client, code, verifier, nonce string) (core.SSOIdentity, error) {
	ctx = oidc.ClientContext(ctx, httpClient)
	token, err := client.OAuth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return core.SSOIdentity{}, errors.New("Microsoft code exchange failed")
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return core.SSOIdentity{}, errors.New("Microsoft did not return an identity token")
	}
	verified, err := client.verifier.Verify(ctx, raw)
	if err != nil || !verified.Expiry.After(entraNow()) {
		return core.SSOIdentity{}, errors.New("Microsoft identity token validation failed")
	}
	var claims struct {
		TenantID        string `json:"tid"`
		AuthorizedParty string `json:"azp"`
		Name            string `json:"name"`
		Email           string `json:"email"`
		NotBefore       int64  `json:"nbf"`
	}
	if err = verified.Claims(&claims); err != nil {
		return core.SSOIdentity{}, errors.New("invalid Microsoft identity claims")
	}
	if subtle.ConstantTimeCompare([]byte(verified.Nonce), []byte(nonce)) != 1 || nonce == "" || claims.TenantID != client.tenantID || strings.TrimSpace(verified.Subject) == "" || len(verified.Subject) > 255 || claims.NotBefore > entraNow().Add(time.Minute).Unix() {
		return core.SSOIdentity{}, errors.New("Microsoft identity does not match this sign-in")
	}
	// Bind multi-audience tokens and any explicit authorized party to this client.
	if (len(verified.Audience) > 1 && claims.AuthorizedParty == "") || (claims.AuthorizedParty != "" && claims.AuthorizedParty != client.OAuth.ClientID) {
		return core.SSOIdentity{}, errors.New("Microsoft identity does not match this sign-in")
	}
	name, email := strings.TrimSpace(claims.Name), strings.ToLower(strings.TrimSpace(claims.Email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || len(name) < 2 || len(name) > 120 {
		return core.SSOIdentity{}, ErrSSOProfile
	}
	// Access/refresh tokens and other profile claims are deliberately not retained.
	return core.SSOIdentity{Issuer: verified.Issuer, Subject: verified.Subject, Name: name, Email: email}, nil
}
