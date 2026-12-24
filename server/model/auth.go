package model

import "time"

// Account roles. RoleAdmin is the full administrator; RoleModerator and
// RoleOperator are scoped admin roles (see admin_role.go); RoleUser is a
// normal account.
const (
	RoleAdmin     = "admin"
	RoleModerator = "moderator"
	RoleOperator  = "operator"
	RoleUser      = "user"
)

// Session is a login session. Tokens are stored hashed by the store; the
// plaintext token only exists in the cookie or Authorization header.
type Session struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// APIToken is a long-lived token for third-party clients and the SDK. The
// plaintext token is shown once at creation; only its hash is stored.
type APIToken struct {
	ID         string     `json:"id"`
	AccountID  string     `json:"account_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}
