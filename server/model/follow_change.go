package model

import "time"

// FollowChange is an entry in the followers collection change log used for
// incremental follower sync. AccountID is the local followee account.
type FollowChange struct {
	AccountID  string    `json:"account_id"`
	FollowerID string    `json:"follower_id"`
	Removed    bool      `json:"removed,omitempty"`
	At         time.Time `json:"at"`
}
