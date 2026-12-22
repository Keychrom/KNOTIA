package model

import "time"

// WebSubSubscription is a persisted WebSub (PubSubHubbub) subscription for one
// feed. CallbackToken and Secret are sensitive and are never returned by the
// feed API; they are persisted in the state snapshot.
type WebSubSubscription struct {
	FeedID        string     `json:"feed_id"`
	AccountID     string     `json:"account_id,omitempty"`
	HubURL        string     `json:"hub_url"`
	Topic         string     `json:"topic"`
	CallbackToken string     `json:"callback_token"`
	Secret        string     `json:"secret"`
	Verified      bool       `json:"verified,omitempty"`
	SubscribedAt  time.Time  `json:"subscribed_at"`
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	LastPushAt    *time.Time `json:"last_push_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

// CloneWebSubSubscription returns a deep copy of a subscription.
func CloneWebSubSubscription(s *WebSubSubscription) WebSubSubscription {
	cp := *s
	if s.VerifiedAt != nil {
		t := *s.VerifiedAt
		cp.VerifiedAt = &t
	}
	if s.ExpiresAt != nil {
		t := *s.ExpiresAt
		cp.ExpiresAt = &t
	}
	if s.LastPushAt != nil {
		t := *s.LastPushAt
		cp.LastPushAt = &t
	}
	return cp
}
