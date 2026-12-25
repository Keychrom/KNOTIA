package model

import "time"

// KnownClient records a login fingerprint (client IP + User-Agent) seen for an
// account. It powers new-device detection and trusted-device inheritance for
// future sessions.
type KnownClient struct {
	AccountID   string    `json:"account_id"`
	Key         string    `json:"key"`
	IP          string    `json:"ip,omitempty"`
	UserAgent   string    `json:"user_agent,omitempty"`
	Trusted     bool      `json:"trusted,omitempty"`
	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	LoginCount  int       `json:"login_count"`
}
