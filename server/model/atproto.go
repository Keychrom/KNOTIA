package model

import "time"

// ATProtoSession is a persisted AT Protocol OAuth session for a local KNOTIA
// account. Access/refresh tokens and the DPoP private key are sensitive; they
// are stored server-side only (JSON snapshot / PostgreSQL state table) and
// must never be returned by APIs.
type ATProtoSession struct {
	AccountID     string     `json:"account_id"`
	DID           string     `json:"did"`
	Handle        string     `json:"handle,omitempty"`
	PDS           string     `json:"pds"`
	AccessToken   string     `json:"access_token"`
	RefreshToken  string     `json:"refresh_token,omitempty"`
	TokenExpiry   *time.Time `json:"token_expiry,omitempty"`
	TokenEndpoint string     `json:"token_endpoint"`
	ClientID      string     `json:"client_id"`
	DPoPKey       string     `json:"dpop_key"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// CloneATProtoSession returns a deep copy suitable for storage or returning to
// callers.
func CloneATProtoSession(in *ATProtoSession) ATProtoSession {
	cp := *in
	if in.TokenExpiry != nil {
		t := *in.TokenExpiry
		cp.TokenExpiry = &t
	}
	return cp
}
