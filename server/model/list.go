package model

import "time"

// UserList is a private, per-account curation list of accounts whose posts can
// be viewed together as a dedicated timeline.
type UserList struct {
	ID          string    `json:"id"`
	AccountID   string    `json:"account_id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ListMember is one account included in a user list. Author is an actor
// snapshot captured when the member is added (local or remote).
type ListMember struct {
	ID        string    `json:"id"`
	ListID    string    `json:"list_id"`
	Author    Author    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
}
