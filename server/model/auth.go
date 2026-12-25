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
	ID         string     `json:"id"`
	AccountID  string     `json:"account_id"`
	UserAgent  string     `json:"user_agent,omitempty"`
	IP         string     `json:"ip,omitempty"`
	NewDevice  bool       `json:"new_device,omitempty"`
	Trusted    bool       `json:"trusted,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// SessionMeta carries request metadata recorded when a session is created.
type SessionMeta struct {
	UserAgent string
	IP        string
	NewDevice bool
	Trusted   bool
}

// APIToken is a long-lived token for third-party clients and the SDK. The
// plaintext token is shown once at creation; only its hash is stored.
type APIToken struct {
	ID         string     `json:"id"`
	AccountID  string     `json:"account_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes,omitempty"`
	AllowedIPs []string   `json:"allowed_ips,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// API token scope names. Empty Scopes means full legacy access.
const (
	APITokenScopeRead  = "read"
	APITokenScopeWrite = "write"
	APITokenScopeAdmin = "admin"
)

// APITokenScopeNames lists all valid API token scopes.
var APITokenScopeNames = []string{APITokenScopeRead, APITokenScopeWrite, APITokenScopeAdmin}

// IsValidAPITokenScope reports whether scope is a known API token scope.
func IsValidAPITokenScope(scope string) bool {
	for _, known := range APITokenScopeNames {
		if scope == known {
			return true
		}
	}
	return false
}
