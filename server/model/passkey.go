package model

import (
	"encoding/json"
	"time"
)

// Passkey is a WebAuthn credential registered to a local account. Credential
// holds the serialized webauthn.Credential (public key, sign counter, flags).
type Passkey struct {
	ID         string          `json:"id"`
	AccountID  string          `json:"account_id"`
	Name       string          `json:"name,omitempty"`
	Credential json.RawMessage `json:"credential"`
	CreatedAt  time.Time       `json:"created_at"`
	LastUsedAt *time.Time      `json:"last_used_at,omitempty"`
}
