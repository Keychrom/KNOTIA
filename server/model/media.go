package model

import "time"

// Media is an uploaded media object stored on the local instance and served
// under /media/{id}. Media URLs are relative to the instance so the same
// record works behind any public hostname.
type Media struct {
	ID          string    `json:"id"`
	AccountID   string    `json:"account_id"`
	Filename    string    `json:"filename,omitempty"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	Storage     string    `json:"storage,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// URL returns the instance-relative URL of the media object.
func (m Media) URL() string {
	return "/media/" + m.ID
}
