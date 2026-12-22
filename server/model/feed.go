package model

import "time"

// Feed is an RSS or Atom feed subscription owned by an account. Items fetched
// from the feed are imported as posts with rss/atom provenance.
type Feed struct {
	ID              string     `json:"id"`
	AccountID       string     `json:"account_id"`
	URL             string     `json:"url"`
	Title           string     `json:"title,omitempty"`
	SiteURL         string     `json:"site_url,omitempty"`
	Protocol        Protocol   `json:"protocol"` // rss | atom
	ETag            string     `json:"etag,omitempty"`
	LastModified    string     `json:"last_modified,omitempty"`
	LastFetchedAt   *time.Time `json:"last_fetched_at,omitempty"`
	LastSuccessAt   *time.Time `json:"last_success_at,omitempty"`
	HubURL          string     `json:"hub_url,omitempty"`
	WebSubActive    bool       `json:"websub_active,omitempty"`
	IncludeKeywords []string   `json:"include_keywords,omitempty"`
	ExcludeKeywords []string   `json:"exclude_keywords,omitempty"`
	RequireMedia    bool       `json:"require_media,omitempty"`
	LastStatus      string     `json:"last_status,omitempty"` // ok | error
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}
