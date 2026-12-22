package model

import "time"

// Announcement is an instance-wide notice created by an admin and shown to
// logged-in users as a dismissible banner.
type Announcement struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Active    bool       `json:"active"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// AnnouncementActiveAt reports whether the announcement should be shown at
// time now.
func (a Announcement) ActiveAt(now time.Time) bool {
	if !a.Active {
		return false
	}
	if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
		return false
	}
	return true
}
