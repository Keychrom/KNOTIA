package model

import "time"

// Mute kinds.
const (
	MuteKindAccount = "account"
	MuteKindKeyword = "keyword"
	MuteKindThread  = "thread"
)

// Mute hides an account's posts or posts containing a keyword from the
// muting account's timelines, search, notifications and other listings. Mutes
// are local preferences and are never federated.
type Mute struct {
	ID             string    `json:"id"`
	AccountID      string    `json:"account_id"`
	Kind           string    `json:"kind"` // account | keyword | thread
	PostID         string    `json:"post_id,omitempty"`
	PostPreview    string    `json:"post_preview,omitempty"`
	TargetID       string    `json:"target_id,omitempty"`
	LocalAccountID string    `json:"local_account_id,omitempty"`
	Handle         string    `json:"handle,omitempty"`
	DisplayName    string    `json:"display_name,omitempty"`
	Protocol       Protocol  `json:"protocol,omitempty"`
	Keyword        string    `json:"keyword,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Block hides an account's content in both directions and prevents follow /
// reply / reaction interactions between the blocker and the blocked actor.
// Blocks are local preferences and are never federated.
type Block struct {
	ID             string    `json:"id"`
	AccountID      string    `json:"account_id"`
	TargetID       string    `json:"target_id"`
	LocalAccountID string    `json:"local_account_id,omitempty"`
	Handle         string    `json:"handle,omitempty"`
	DisplayName    string    `json:"display_name,omitempty"`
	Protocol       Protocol  `json:"protocol,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Bookmark saves a post for later reading for one account.
type Bookmark struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	PostID    string    `json:"post_id"`
	Folder    string    `json:"folder,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}
