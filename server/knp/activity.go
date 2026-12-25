package knp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// ProtocolVersion is the KNP version advertised in discovery.
const ProtocolVersion = "0.1"

// Capabilities advertised by this build.
var Capabilities = []string{
	"create", "update", "delete", "follow", "like", "emoji_react", "announce", "vote", "move",
}

// Activity types in KNP v0.1.
const (
	ActivityCreate     = "Create"
	ActivityUpdate     = "Update"
	ActivityDelete     = "Delete"
	ActivityFollow     = "Follow"
	ActivityAccept     = "Accept"
	ActivityReject     = "Reject"
	ActivityLike       = "Like"
	ActivityEmojiReact = "EmojiReact"
	ActivityUndo       = "Undo"
	ActivityAnnounce   = "Announce"
	ActivityVote       = "Vote"
	ActivityMove       = "Move"
)

// VoteObject is the object of a Vote activity (poll votes on a post).
type VoteObject struct {
	PostID    string   `json:"post_id"`
	OptionIDs []string `json:"option_ids"`
}

// Signature is the embedded signature over the canonical activity JSON
// (everything except the signature field itself).
type Signature struct {
	KeyID     string `json:"keyId"`
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}

// Activity is the KNP envelope.
type Activity struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Actor     string          `json:"actor"`
	Published time.Time       `json:"published"`
	Object    json.RawMessage `json:"object,omitempty"`
	To        []string        `json:"to,omitempty"`
	Emoji     string          `json:"emoji,omitempty"`
	EmojiURL  string          `json:"emoji_url,omitempty"`
	Signature *Signature      `json:"signature,omitempty"`
}

// ObjectRef is a reference to an object, actor or activity.
type ObjectRef struct {
	ID    string `json:"id"`
	Type  string `json:"type,omitempty"`
	Actor string `json:"actor,omitempty"`
}

// NewActivity builds an activity envelope with object serialized as JSON.
func NewActivity(typ, actor string, object any, to []string, now time.Time) (*Activity, error) {
	raw, err := json.Marshal(object)
	if err != nil {
		return nil, fmt.Errorf("knp: encode activity object: %w", err)
	}
	return &Activity{
		ID:        model.NewID("activity"),
		Type:      typ,
		Actor:     actor,
		Published: now.UTC(),
		Object:    raw,
		To:        to,
	}, nil
}

// ObjectID extracts the referenced object ID from Object. It accepts an inline
// object with an "id" field, a reference object, or a bare JSON string.
func (a *Activity) ObjectID() string {
	trimmed := strings.TrimSpace(string(a.Object))
	if trimmed == "" {
		return ""
	}
	var s string
	if err := json.Unmarshal(a.Object, &s); err == nil {
		return s
	}
	var ref ObjectRef
	if err := json.Unmarshal(a.Object, &ref); err == nil {
		return ref.ID
	}
	return ""
}

// ObjectRef decodes Object into an ObjectRef (empty when not an object).
func (a *Activity) ObjectRef() ObjectRef {
	var ref ObjectRef
	_ = json.Unmarshal(a.Object, &ref)
	return ref
}

// Discovery is the document served at /.well-known/knotia.
type Discovery struct {
	Knotia       string   `json:"knotia"`
	Instance     string   `json:"instance"`
	Domain       string   `json:"domain"`
	KeyID        string   `json:"keyId"`
	PublicKey    string   `json:"publicKey"`
	Inbox        string   `json:"inbox"`
	Capabilities []string `json:"capabilities"`
	Protocols    []string `json:"protocols,omitempty"`
}

// KeyDocument is served at the keyId URL.
type KeyDocument struct {
	KeyID        string        `json:"keyId"`
	Algorithm    string        `json:"algorithm"`
	PublicKey    string        `json:"publicKey"`
	PreviousKeys []PreviousKey `json:"previousKeys,omitempty"`
}

// ActorDocument is the remote view of a KNOTIA user profile.
type ActorDocument struct {
	ID          string    `json:"id"`
	Username    string    `json:"username,omitempty"`
	Handle      string    `json:"handle,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	Bio         string    `json:"bio,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	PublicKey   string    `json:"public_key,omitempty"`
	Instance    string    `json:"instance,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

// SignActivity computes and attaches the embedded signature over the
// canonical JSON of the activity (with the signature field cleared).
func SignActivity(key *Key, a *Activity) error {
	if key == nil || !key.Ready() {
		return fmt.Errorf("knp: signing key is not ready")
	}
	canonical := *a
	canonical.Signature = nil
	payload, err := json.Marshal(canonical)
	if err != nil {
		return fmt.Errorf("knp: encode activity: %w", err)
	}
	a.Signature = &Signature{
		KeyID:     key.KeyID,
		Algorithm: SignatureAlgorithm,
		Value:     key.SignBase64(payload),
	}
	return nil
}

// VerifyActivitySignature verifies the embedded signature on an activity.
func VerifyActivitySignature(ctx context.Context, a *Activity, resolver KeyResolver) error {
	if a.Signature == nil || a.Signature.Value == "" {
		return fmt.Errorf("%w: activity signature missing", ErrMissingSignature)
	}
	if a.Signature.KeyID == "" {
		return fmt.Errorf("%w: activity signature has no keyId", ErrMissingSignature)
	}
	if a.Signature.Algorithm != "" && a.Signature.Algorithm != SignatureAlgorithm {
		return fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidSignature, a.Signature.Algorithm)
	}
	canonical := *a
	canonical.Signature = nil
	payload, err := json.Marshal(canonical)
	if err != nil {
		return fmt.Errorf("knp: encode activity: %w", err)
	}
	pubKeys, err := resolvePublicKeys(ctx, resolver, a.Signature.KeyID)
	if err != nil {
		return fmt.Errorf("knp: resolve key %s: %w", a.Signature.KeyID, err)
	}
	return VerifyBase64Any(pubKeys, payload, a.Signature.Value)
}
