package model

import (
	"encoding/json"
	"time"
)

// Attachment is a media attachment on a post.
type Attachment struct {
	URL         string `json:"url"`
	MediaType   string `json:"media_type,omitempty"`
	Description string `json:"description,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// Tag is a hashtag or mention attached to a post.
type Tag struct {
	Type string `json:"type"` // hashtag | mention
	Name string `json:"name"`
	Href string `json:"href,omitempty"`
}

// Source records where an object came from. For native objects Protocol is
// "knotia" and canonical/source IDs are identical.
type Source struct {
	Protocol           Protocol  `json:"protocol"`
	CanonicalObjectID  string    `json:"canonical_object_id"`
	SourceObjectID     string    `json:"source_object_id,omitempty"`
	SourceAuthorID     string    `json:"source_author_id,omitempty"`
	SourceInstance     string    `json:"source_instance,omitempty"`
	OriginalTimestamp  time.Time `json:"original_timestamp"`
	ReceivedTimestamp  time.Time `json:"received_timestamp"`
	SignatureReference string    `json:"signature_reference,omitempty"`
}

// Post is a KNOTIA post object (native or imported from an external protocol).
type Post struct {
	ID             string     `json:"id"`
	Author         Author     `json:"author"`
	Content        string     `json:"content"`
	ContentWarning string     `json:"content_warning,omitempty"`
	Visibility     Visibility `json:"visibility"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
	InReplyTo      string     `json:"in_reply_to,omitempty"`
	QuotedPostID   string     `json:"quoted_post_id,omitempty"`
	// QuotedSnapshot carries a copy of the quoted post for remote KNOTIA
	// instances that do not have the referenced post locally. It is populated
	// on outbound KNP delivery and preserved on import.
	QuotedSnapshot *Post        `json:"quoted_snapshot,omitempty"`
	Poll           *Poll        `json:"poll,omitempty"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	Tags           []Tag        `json:"tags,omitempty"`
	Mentions       []string     `json:"mentions,omitempty"`
	// EmojiURLs maps custom emoji shortcodes (without colons) to image URLs
	// carried by federated posts (ActivityPub Emoji tags / KNP emoji_urls).
	EmojiURLs map[string]string `json:"emoji_urls,omitempty"`
	Community *CommunityInfo    `json:"community,omitempty"`
	Source    Source            `json:"source"`
	Deleted   bool              `json:"deleted,omitempty"`
	DeletedAt *time.Time        `json:"deleted_at,omitempty"`
	Edited    bool              `json:"edited,omitempty"`

	// Original holds the raw source payload for imported objects. It is kept
	// for verification and re-mapping, and is never exposed by the API.
	Original json.RawMessage `json:"-"`
}

// IsNative reports whether the post was created on KNOTIA.
func (p *Post) IsNative() bool {
	return p.Source.Protocol == ProtocolKnotia
}
