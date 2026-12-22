package model

import "time"

// SavedSearch is a search query saved by an account for quick reuse.
type SavedSearch struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	Query     string    `json:"query"`
	CreatedAt time.Time `json:"created_at"`
}
