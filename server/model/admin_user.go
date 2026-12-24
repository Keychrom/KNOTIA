package model

import "time"

// AdminUserMeta stores administrator-managed metadata for a local account.
// It is kept separate from Account so notes and suspension details are never
// exposed through public account views.
type AdminUserMeta struct {
	AccountID      string     `json:"account_id"`
	Note           string     `json:"note,omitempty"`
	DisabledReason string     `json:"disabled_reason,omitempty"`
	DisabledUntil  *time.Time `json:"disabled_until,omitempty"`
	DisabledAt     *time.Time `json:"disabled_at,omitempty"`
	DisabledBy     string     `json:"disabled_by,omitempty"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// PasswordReset is a one-time password reset code issued by an administrator.
// Only the hash of the plaintext code is used as the store key.
type PasswordReset struct {
	AccountID string    `json:"account_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}
