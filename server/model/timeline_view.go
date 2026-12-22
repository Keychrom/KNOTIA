package model

import "time"

// TimelineView is a saved custom federation timeline tab owned by an account:
// a name plus a set of source protocols to include.
type TimelineView struct {
	ID        string     `json:"id"`
	AccountID string     `json:"account_id"`
	Name      string     `json:"name"`
	Protocols []Protocol `json:"protocols"`
	CreatedAt time.Time  `json:"created_at"`
}

// TimelineViewProtocols lists the protocols selectable for custom timeline
// views, in display order.
func TimelineViewProtocols() []Protocol {
	return []Protocol{
		ProtocolKnotia, ProtocolActivityPub, ProtocolNostr,
		ProtocolATProto, ProtocolConcrnt, ProtocolMatrix, ProtocolRSS, ProtocolAtom,
	}
}
