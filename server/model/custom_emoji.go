package model

import "time"

// CustomEmoji is an instance-managed custom emoji entry referenced in posts
// and other text as :shortcode:.
type CustomEmoji struct {
	Shortcode string    `json:"shortcode"`
	URL       string    `json:"url"`
	Category  string    `json:"category,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CloneCustomEmoji returns a copy of the emoji.
func CloneCustomEmoji(e *CustomEmoji) CustomEmoji {
	if e == nil {
		return CustomEmoji{}
	}
	return *e
}
