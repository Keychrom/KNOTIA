package model

import "time"

// Draft statuses.
const (
	DraftStatusDraft     = "draft"
	DraftStatusScheduled = "scheduled"
	DraftStatusFailed    = "failed"
)

// DraftPoll is the editable poll definition stored on a draft. The actual
// poll (with option IDs and expiry) is built when the draft is published.
type DraftPoll struct {
	Options   []string `json:"options"`
	Multiple  bool     `json:"multiple,omitempty"`
	ExpiresIn int      `json:"expires_in,omitempty"` // seconds from publish time
}

// Draft is an unpublished post owned by an account. It can be a manual draft
// or a scheduled post to be published by the background scheduler.
type Draft struct {
	ID             string       `json:"id"`
	AccountID      string       `json:"account_id"`
	Content        string       `json:"content"`
	ContentWarning string       `json:"content_warning,omitempty"`
	Visibility     Visibility   `json:"visibility"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	QuotedPostID   string       `json:"quoted_post_id,omitempty"`
	Poll           *DraftPoll   `json:"poll,omitempty"`
	ScheduledAt    *time.Time   `json:"scheduled_at,omitempty"`
	Status         string       `json:"status"` // draft | scheduled | failed
	Error          string       `json:"error,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// CloneDraft returns a deep copy safe to store or return.
func CloneDraft(d *Draft) Draft {
	cp := *d
	if d.Attachments != nil {
		cp.Attachments = append([]Attachment(nil), d.Attachments...)
	}
	if d.Poll != nil {
		poll := *d.Poll
		poll.Options = append([]string(nil), d.Poll.Options...)
		cp.Poll = &poll
	}
	if d.ScheduledAt != nil {
		t := *d.ScheduledAt
		cp.ScheduledAt = &t
	}
	return cp
}
