package model

import "time"

// FederationEntry describes a domain on the instance allow or block list.
// Reason, AddedAt and AddedBy are administrator metadata and may be empty for
// entries migrated from older snapshots.
type FederationEntry struct {
	Domain  string    `json:"domain"`
	Reason  string    `json:"reason,omitempty"`
	AddedAt time.Time `json:"added_at,omitempty"`
	AddedBy string    `json:"added_by,omitempty"`
}
