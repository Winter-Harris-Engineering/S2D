package auth

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"s2d/internal/core"
)

func TestEntraCloudAuthoritiesAndIssuerIsolation(t *testing.T) {
	for cloud, host := range map[core.AzureCloud]string{
		core.AzurePublic:       "login.microsoftonline.com",
		core.AzureUSGovernment: "login.microsoftonline.us",
		core.AzureChina:        "login.partner.microsoftonline.cn",
	} {
		t.Run(string(cloud), func(t *testing.T) {
			f := newEntraProviderFixture(t, cloud)
			want := "https://" + host + "/" + entraTestTenant + "/v2.0"
			if f.issuer != want {
				t.Fatalf("issuer=%s, want %s", f.issuer, want)
			}
			client := f.client(t)
			if !strings.HasPrefix(client.OAuth.Endpoint.AuthURL, want+"/") || !strings.HasPrefix(client.OAuth.Endpoint.TokenURL, want+"/") {
				t.Fatal("OAuth endpoints used a different cloud")
			}
			f.respond(signEntraClaims(t, f.key, f.claims(), "RS256"))
			identity, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce)
			if err != nil || identity.Issuer != want || identity.Email != "ada@example.test" {
				t.Fatalf("identity=%+v, err=%v", identity, err)
			}
			for other := range map[core.AzureCloud]bool{core.AzurePublic: true, core.AzureUSGovernment: true, core.AzureChina: true} {
				if other == cloud {
					continue
				}
				claims := f.claims()
				claims["iss"], _ = EntraIssuer(other, entraTestTenant)
				f.respond(signEntraClaims(t, f.key, claims, "RS256"))
				if _, err := client.Authenticate(context.Background(), f.http, entraTestCode, entraTestVerifier, entraTestNonce); err == nil {
					t.Fatal("accepted an identity issued in another cloud")
				}
			}
		})
	}
}

func TestUnknownEntraCloudNeverMakesDiscoveryRequest(t *testing.T) {
	client := &http.Client{Transport: entraTransportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unknown cloud caused a network request")
		return nil, nil
	})}
	for _, cloud := range []core.AzureCloud{"unknown", "https://attacker.example", "PUBLIC"} {
		if got, err := NewEntraClient(context.Background(), core.SSOConfiguration{Cloud: cloud, TenantID: entraTestTenant}, "", "", client); err == nil || got != nil {
			t.Fatalf("accepted %q", cloud)
		}
	}
}
