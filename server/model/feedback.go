package model

import "time"

// Feedback categories and statuses.
const (
	FeedbackCategoryBug     = "bug"
	FeedbackCategoryFeature = "feature"
	FeedbackCategoryOther   = "other"
)

const (
	FeedbackStatusOpen       = "open"
	FeedbackStatusInProgress = "in_progress"
	FeedbackStatusResolved   = "resolved"
	FeedbackStatusDismissed  = "dismissed"
)

// Feedback is a message submitted by an account through the in-app feedback
// corner. Admins can triage it (status, reply) from the admin console.
type Feedback struct {
	ID         string    `json:"id"`
	AccountID  string    `json:"account_id"`
	Category   string    `json:"category"`
	Subject    string    `json:"subject,omitempty"`
	Message    string    `json:"message"`
	Status     string    `json:"status"`
	AdminReply string    `json:"admin_reply,omitempty"`
	AdminID    string    `json:"admin_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
