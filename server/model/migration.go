package model

// MigrationResult summarizes an account Move operation.
type MigrationResult struct {
	Account              Account    `json:"account"`
	TargetHandle         string     `json:"target_handle"`
	TargetAccountID      string     `json:"target_account_id,omitempty"`
	TargetActorURL       string     `json:"target_actor_url,omitempty"`
	FollowersMoved       int        `json:"followers_moved"`
	MediaMoved           int        `json:"media_moved,omitempty"`
	DMConversationsMoved int        `json:"dm_conversations_moved,omitempty"`
	DMMessagesMoved      int        `json:"dm_messages_moved,omitempty"`
	Deliveries           []Delivery `json:"deliveries,omitempty"`
	MovedAt              string     `json:"moved_at,omitempty"`
}
