package model

import "time"

// External integration provider identifiers. Linoa is implemented; Fluxer and
// Zulip are reserved for future providers in the same registry.
const (
	IntegrationProviderLinoa  = "linoa"
	IntegrationProviderFluxer = "fluxer"
	IntegrationProviderZulip  = "zulip"
)

// ExternalIntegration is one account's connected external chat service. OAuth
// tokens are stored server-side and never returned by the API.
type ExternalIntegration struct {
	ID                  string     `json:"id"`
	AccountID           string     `json:"account_id"`
	Provider            string     `json:"provider"`
	ServerURL           string     `json:"server_url"`
	APIBase             string     `json:"api_base,omitempty"`
	ClientID            string     `json:"client_id"`
	AuthMode            string     `json:"auth_mode,omitempty"`  // oauth_pkce | token | api_key
	TokenKind           string     `json:"token_kind,omitempty"` // bot | user | api_key
	CredentialUser      string     `json:"credential_user,omitempty"`
	ExternalUserID      string     `json:"external_user_id,omitempty"`
	ExternalHandle      string     `json:"external_handle,omitempty"`
	ExternalDisplayName string     `json:"external_display_name,omitempty"`
	ExternalAvatarURL   string     `json:"external_avatar_url,omitempty"`
	Scope               string     `json:"scope,omitempty"`
	AccessToken         string     `json:"access_token,omitempty"`
	RefreshToken        string     `json:"refresh_token,omitempty"`
	TokenExpiresAt      *time.Time `json:"token_expires_at,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// CloneExternalIntegration returns a deep copy suitable for storage or
// returning to callers.
func CloneExternalIntegration(in *ExternalIntegration) ExternalIntegration {
	cp := *in
	if in.TokenExpiresAt != nil {
		t := *in.TokenExpiresAt
		cp.TokenExpiresAt = &t
	}
	return cp
}
