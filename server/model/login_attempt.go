package model

import "time"

// LoginAttempt records one login outcome for administrator visibility.
// User-Agent is truncated and usernames are kept only for admin display.
type LoginAttempt struct {
	ID        string    `json:"id"`
	IP        string    `json:"ip"`
	Username  string    `json:"username,omitempty"`
	Success   bool      `json:"success"`
	Reason    string    `json:"reason,omitempty"`
	UserAgent string    `json:"user_agent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// LockedIP describes an IP currently blocked by the login failure limit.
type LockedIP struct {
	IP                string `json:"ip"`
	Failures          int    `json:"failures"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
}
