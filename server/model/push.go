package model

import "time"

// PushSubscription is a browser Web Push subscription registered by an
// account. Keys are the subscription's p256dh and auth secrets encoded as
// base64url, exactly as produced by PushSubscription.toJSON() in browsers.
type PushSubscription struct {
	ID           string     `json:"id"`
	AccountID    string     `json:"account_id"`
	Endpoint     string     `json:"endpoint"`
	P256DH       string     `json:"p256dh"`
	Auth         string     `json:"auth"`
	UserAgent    string     `json:"user_agent,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	FailureCount int        `json:"failure_count,omitempty"`
}

// PushPreference stores per-account Web Push notification type toggles.
// Types missing from the map default to enabled.
type PushPreference struct {
	AccountID string          `json:"account_id"`
	Types     map[string]bool `json:"types,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// PushPreferenceTypes lists the notification types users can enable or disable
// for Web Push, in display order.
var PushPreferenceTypes = []string{
	NotificationFollow,
	NotificationReply,
	NotificationMention,
	NotificationLike,
	NotificationReaction,
	NotificationRepost,
	NotificationDM,
	"poll_vote",
	"scheduled_post",
	NotificationFeedback,
	NotificationLoginAlert,
}

// IsPushPreferenceType reports whether key is a known push preference type.
func IsPushPreferenceType(key string) bool {
	for _, t := range PushPreferenceTypes {
		if t == key {
			return true
		}
	}
	return false
}
