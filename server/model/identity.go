package model

import "time"

// Account is a native KNOTIA account.
// ProfileLink is a labelled external link shown on a local account profile.
type ProfileLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type Account struct {
	ID           string        `json:"id"`
	Username     string        `json:"username"`
	Handle       string        `json:"handle"`
	DisplayName  string        `json:"display_name"`
	Bio          string        `json:"bio,omitempty"`
	AvatarURL    string        `json:"avatar_url,omitempty"`
	HeaderURL    string        `json:"header_url,omitempty"`
	PinnedPostID string        `json:"pinned_post_id,omitempty"`
	Links        []ProfileLink `json:"links,omitempty"`
	PublicKey    string        `json:"public_key,omitempty"`
	Role         string        `json:"role,omitempty"`
	Disabled     bool          `json:"disabled,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
	// Account migration (v0.8.18). MovedTo* are set on the old account after
	// a Move; AlsoKnownAs on the successor account lists previous
	// ActivityPub actor URLs (alsoKnownAs alias).
	MovedToHandle    string     `json:"moved_to_handle,omitempty"`
	MovedToAccountID string     `json:"moved_to_account_id,omitempty"`
	MovedToActorURL  string     `json:"moved_to_actor_url,omitempty"`
	MovedAt          *time.Time `json:"moved_at,omitempty"`
	AlsoKnownAs      []string   `json:"also_known_as,omitempty"`
}

// LinkedIdentity is an independent external identity associated with a KNOTIA
// account through proof of ownership.
type LinkedIdentity struct {
	ID            string     `json:"id"`
	AccountID     string     `json:"account_id"`
	Protocol      Protocol   `json:"protocol"`
	Identifier    string     `json:"identifier"`
	DisplayHandle string     `json:"display_handle,omitempty"`
	Instance      string     `json:"instance,omitempty"`
	Proof         Proof      `json:"proof"`
	Verified      bool       `json:"verified"`
	CreatedAt     time.Time  `json:"created_at"`
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
}

// Proof describes how ownership of an external identity was demonstrated.
type Proof struct {
	Method    string `json:"method"`              // http-get | nostr-signature | atproto-did
	Challenge string `json:"challenge,omitempty"` // server-issued nonce
	Signature string `json:"signature,omitempty"` // proof payload
}

// ActorKey is the RSA key pair used for ActivityPub HTTP Signatures of a
// native account. PrivatePEM is sensitive and must never be exposed by APIs.
type ActorKey struct {
	PublicPEM  string `json:"public_pem"`
	PrivatePEM string `json:"private_pem"`
}

// Author identifies the author of a post or actor of an interaction. For local
// accounts, Protocol is "knotia" and LocalAccountID is set.
type Author struct {
	Protocol       Protocol `json:"protocol"`
	ID             string   `json:"id"`
	Handle         string   `json:"handle,omitempty"`
	DisplayName    string   `json:"display_name,omitempty"`
	AvatarURL      string   `json:"avatar_url,omitempty"`
	Instance       string   `json:"instance,omitempty"`
	LocalAccountID string   `json:"local_account_id,omitempty"`
}

// IsLocal reports whether the author is a native KNOTIA account.
func (a Author) IsLocal() bool {
	return a.Protocol == ProtocolKnotia && a.LocalAccountID != ""
}

// AuthorFromAccount builds the Author representation of a local account.
func AuthorFromAccount(a *Account) Author {
	return Author{
		Protocol:       ProtocolKnotia,
		ID:             a.ID,
		Handle:         a.Handle,
		DisplayName:    a.DisplayName,
		AvatarURL:      a.AvatarURL,
		LocalAccountID: a.ID,
	}
}
