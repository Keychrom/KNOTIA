package model

import "time"

// AccountEmail stores a private email address and verification state for one
// account. It is never exposed on public account views.
type AccountEmail struct {
	AccountID     string          `json:"account_id"`
	Email         string          `json:"email,omitempty"`
	Verified      bool            `json:"verified,omitempty"`
	VerifiedAt    *time.Time      `json:"verified_at,omitempty"`
	PendingEmail  string          `json:"pending_email,omitempty"`
	CodeHash      string          `json:"code_hash,omitempty"`
	CodeExpiresAt *time.Time      `json:"code_expires_at,omitempty"`
	LastSentAt    *time.Time      `json:"last_sent_at,omitempty"`
	NotifyTypes   map[string]bool `json:"notify_types,omitempty"`
	UpdatedAt     time.Time       `json:"updated_at"`
}
