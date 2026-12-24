package model

import "time"

// Announcement is an instance-wide notice created by an admin and shown to
// logged-in users as a dismissible banner. When PublishAt is set in the
// future the notice is scheduled and only becomes visible at that time;
// Active=false keeps it as a draft.
type Announcement struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Active    bool       `json:"active"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	PublishAt *time.Time `json:"publish_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// AnnouncementState labels the lifecycle state of an announcement at a point
// in time: draft (not active), scheduled (active but publish_at in the
// future), expired (expires_at reached) or active.
func (a Announcement) StateAt(now time.Time) string {
	if !a.Active {
		return "draft"
	}
	if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
		return "expired"
	}
	if a.PublishAt != nil && now.Before(*a.PublishAt) {
		return "scheduled"
	}
	return "active"
}

// ActiveAt reports whether the announcement should be shown at time now.
func (a Announcement) ActiveAt(now time.Time) bool {
	if !a.Active {
		return false
	}
	if a.PublishAt != nil && now.Before(*a.PublishAt) {
		return false
	}
	if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
		return false
	}
	return true
}
