package model

import "time"

// DM conversation kinds.
const (
	ConversationKindDirect = "direct"
	ConversationKindGroup  = "group"
)

// Conversation is a local-instance direct or group message thread. DMs are
// never federated; participants are local accounts on this KNOTIA instance.
type Conversation struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"` // direct | group
	Title          string    `json:"title,omitempty"`
	ParticipantIDs []string  `json:"participant_ids"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// DirectMessage is one message in a conversation.
type DirectMessage struct {
	ID             string       `json:"id"`
	ConversationID string       `json:"conversation_id"`
	SenderID       string       `json:"sender_id"`
	Sender         Author       `json:"sender"`
	Content        string       `json:"content"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
}

// DMReadState records the last message an account has read in a conversation.
type DMReadState struct {
	ConversationID    string    `json:"conversation_id"`
	AccountID         string    `json:"account_id"`
	LastReadMessageID string    `json:"last_read_message_id,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// CloneConversation returns a deep copy safe to store or return.
func CloneConversation(c *Conversation) Conversation {
	cp := *c
	cp.ParticipantIDs = append([]string(nil), c.ParticipantIDs...)
	return cp
}

// CloneDirectMessage returns a deep copy safe to store or return.
func CloneDirectMessage(m *DirectMessage) DirectMessage {
	cp := *m
	if m.Attachments != nil {
		cp.Attachments = append([]Attachment(nil), m.Attachments...)
	}
	return cp
}
