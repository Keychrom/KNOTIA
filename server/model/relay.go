package model

import "time"

// Relay is an admin-managed external relay or service endpoint for a
// protocol: ActivityPub relay actors, Nostr WebSocket relays, or AT Protocol
// AppView/relay base URLs.
type Relay struct {
	ID        string    `json:"id"`
	Protocol  Protocol  `json:"protocol"`
	URL       string    `json:"url"`
	Label     string    `json:"label,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	// ActivityPub relay subscription lifecycle. FollowID/FollowSentAt record
	// the active Follow subscription (and are reused after restart); AcceptedAt
	// is set when the relay sends an Accept activity for that Follow.
	FollowID     string     `json:"follow_id,omitempty"`
	FollowSentAt *time.Time `json:"follow_sent_at,omitempty"`
	AcceptedAt   *time.Time `json:"accepted_at,omitempty"`
}

// RelayProtocols lists the protocols that support admin-managed relays.
func RelayProtocols() []Protocol {
	return []Protocol{ProtocolActivityPub, ProtocolNostr, ProtocolATProto, ProtocolConcrnt, ProtocolMatrix}
}
