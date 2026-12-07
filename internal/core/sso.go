package core

import "time"

type AzureCloud string

const (
	AzurePublic       AzureCloud = "public"
	AzureUSGovernment AzureCloud = "usgovernment"
	AzureChina        AzureCloud = "china"
)

// SSOConfiguration never serializes the encrypted credential or revision.
type SSOConfiguration struct {
	Enabled  bool       `json:"enabled"`
	Cloud    AzureCloud `json:"cloud"`
	TenantID string     `json:"tenantId"`
	ClientID string     `json:"clientId"`
	Secret   []byte     `json:"-"`
	Revision string     `json:"-"`
}

type GitHubConfiguration struct {
	Enabled       bool   `json:"enabled"`
	Mode          string `json:"mode"`
	EnterpriseURL string `json:"enterpriseUrl"`
	ClientID      string `json:"clientId"`
	Secret        []byte `json:"-"`
	Revision      string `json:"-"`
}

type SSOFlow struct {
	StateHash   string
	Nonce       string
	Verifier    string
	ReturnTo    string
	LinkUserID  string
	SessionHash string
	Revision    string
	ExpiresAt   time.Time
}

type SSOIdentity struct {
	Issuer  string
	Subject string
	Name    string
	Email   string
}
