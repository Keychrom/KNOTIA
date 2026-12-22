// Package model defines the protocol-agnostic domain model of KNOTIA.
package model

// Protocol identifies a social network protocol known to KNOTIA.
type Protocol string

const (
	ProtocolKnotia      Protocol = "knotia"
	ProtocolActivityPub Protocol = "activitypub"
	ProtocolNostr       Protocol = "nostr"
	ProtocolATProto     Protocol = "atproto"
	ProtocolConcrnt     Protocol = "concrnt"
	ProtocolMatrix      Protocol = "matrix"
	ProtocolRSS         Protocol = "rss"
	ProtocolAtom        Protocol = "atom"
)

// Valid reports whether p is a known protocol.
func (p Protocol) Valid() bool {
	switch p {
	case ProtocolKnotia, ProtocolActivityPub, ProtocolNostr, ProtocolATProto,
		ProtocolConcrnt, ProtocolMatrix, ProtocolRSS, ProtocolAtom:
		return true
	}
	return false
}

// Foreign reports whether p is an external (non-KNOTIA) protocol.
func (p Protocol) Foreign() bool {
	return p != ProtocolKnotia
}

// DisplayName returns the human-readable name of the protocol.
func (p Protocol) DisplayName() string {
	switch p {
	case ProtocolKnotia:
		return "KNOTIA"
	case ProtocolActivityPub:
		return "ActivityPub"
	case ProtocolNostr:
		return "Nostr"
	case ProtocolATProto:
		return "AT Protocol"
	case ProtocolConcrnt:
		return "Concrnt"
	case ProtocolMatrix:
		return "Matrix"
	case ProtocolRSS:
		return "RSS"
	case ProtocolAtom:
		return "Atom"
	default:
		return string(p)
	}
}
