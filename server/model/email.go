package model

import "time"

const (
	// EmailFrequencyInstant sends each notification email as it happens.
	EmailFrequencyInstant = "instant"
	// EmailFrequencyHourly batches notification emails for one hour.
	EmailFrequencyHourly = "hourly"
	// EmailFrequencyDaily batches notification emails for one day.
	EmailFrequencyDaily = "daily"

	// MaxEmailDigestEntries caps the number of summarized notifications kept
	// for a single digest email; further notifications are counted as overflow.
	MaxEmailDigestEntries = 50
)

// EmailDigestEntry is one summarized notification waiting in a digest email.
type EmailDigestEntry struct {
	Type      string    `json:"type"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

// EmailQuietHours suppresses notification emails during a local-time window.
// Start and End are "HH:MM" in the account's UTC offset; windows may cross
// midnight (for example 22:00 to 07:00).
type EmailQuietHours struct {
	Enabled               bool   `json:"enabled"`
	Start                 string `json:"start"`
	End                   string `json:"end"`
	TimezoneOffsetMinutes int    `json:"timezone_offset_minutes"`
}

// AccountEmail stores a private email address and verification state for one
// account. It is never exposed on public account views.
type AccountEmail struct {
	AccountID        string             `json:"account_id"`
	Email            string             `json:"email,omitempty"`
	Verified         bool               `json:"verified,omitempty"`
	VerifiedAt       *time.Time         `json:"verified_at,omitempty"`
	PendingEmail     string             `json:"pending_email,omitempty"`
	CodeHash         string             `json:"code_hash,omitempty"`
	CodeExpiresAt    *time.Time         `json:"code_expires_at,omitempty"`
	LastSentAt       *time.Time         `json:"last_sent_at,omitempty"`
	NotifyTypes      map[string]bool    `json:"notify_types,omitempty"`
	Frequency        string             `json:"frequency,omitempty"`
	QuietHours       *EmailQuietHours   `json:"quiet_hours,omitempty"`
	DigestQueue      []EmailDigestEntry `json:"digest_queue,omitempty"`
	DigestOverflow   int                `json:"digest_overflow,omitempty"`
	DigestSince      *time.Time         `json:"digest_since,omitempty"`
	DigestNotBefore  *time.Time         `json:"digest_not_before,omitempty"`
	DigestLastSentAt *time.Time         `json:"digest_last_sent_at,omitempty"`
	DigestRetryAt    *time.Time         `json:"digest_retry_at,omitempty"`
	UpdatedAt        time.Time          `json:"updated_at"`
}
