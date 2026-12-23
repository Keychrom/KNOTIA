package model

import "time"

// Reaction kinds in the unified model.
const (
	ReactionKindLike   = "like"
	ReactionKindEmoji  = "emoji"
	ReactionKindRepost = "repost"
)

// Reaction is a unified like / emoji reaction / repost record.
type Reaction struct {
	ID             string    `json:"id"`
	PostID         string    `json:"post_id"`
	Actor          Author    `json:"actor"`
	Kind           string    `json:"kind"`
	Emoji          string    `json:"emoji,omitempty"`
	OriginalKind   string    `json:"original_kind,omitempty"`
	Protocol       Protocol  `json:"protocol"`
	SourceObjectID string    `json:"source_object_id,omitempty"`
	Delegated      bool      `json:"delegated,omitempty"`
	Lossy          bool      `json:"lossy,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// ReactionSummary aggregates reactions for a post.
type ReactionSummary struct {
	Likes   int            `json:"likes"`
	Emojis  map[string]int `json:"emojis,omitempty"`
	Reposts int            `json:"reposts"`
}

// Follow is a directed follow edge.
type Follow struct {
	ID        string    `json:"id"`
	Follower  Author    `json:"follower"`
	Followee  Author    `json:"followee"`
	Protocol  Protocol  `json:"protocol"`
	CreatedAt time.Time `json:"created_at"`
}

// Notification types.
const (
	NotificationFollow   = "follow"
	NotificationReply    = "reply"
	NotificationLike     = "like"
	NotificationReaction = "reaction"
	NotificationRepost   = "repost"
	NotificationMention  = "mention"
	NotificationDM       = "direct_message"
	NotificationFeedback = "feedback_update"
)

// Notification is a unified per-account notification.
type Notification struct {
	ID             string    `json:"id"`
	AccountID      string    `json:"account_id"`
	Type           string    `json:"type"`
	PostID         string    `json:"post_id,omitempty"`
	ConversationID string    `json:"conversation_id,omitempty"`
	FeedbackID     string    `json:"feedback_id,omitempty"`
	Actor          Author    `json:"actor"`
	Summary        string    `json:"summary,omitempty"`
	Read           bool      `json:"read"`
	CreatedAt      time.Time `json:"created_at"`
}

// Delivery statuses.
const (
	DeliveryDelivered = "delivered"
	DeliveryPartial   = "partial"
	DeliveryFailed    = "failed"
	DeliveryRefused   = "refused"
)

// Delivery is an audit record of an outbound adapter operation.
type Delivery struct {
	ID             string     `json:"id"`
	AccountID      string     `json:"account_id,omitempty"`
	PostID         string     `json:"post_id,omitempty"`
	Protocol       Protocol   `json:"protocol"`
	Capability     string     `json:"capability"`
	Target         string     `json:"target,omitempty"`
	Status         string     `json:"status"`
	Reason         string     `json:"reason,omitempty"`
	RemoteObjectID string     `json:"remote_object_id,omitempty"`
	Lossy          bool       `json:"lossy,omitempty"`
	Attempts       int        `json:"attempts,omitempty"`
	NextAttemptAt  *time.Time `json:"next_attempt_at,omitempty"`
	DeadLetter     bool       `json:"dead_letter,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}
