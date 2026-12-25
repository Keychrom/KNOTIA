// Package adapter defines the contract every external protocol adapter
// implements, together with capability declarations and a registry.
package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// Capability names an operation an adapter may support.
type Capability string

const (
	CapFetchProfile  Capability = "fetch_profile"
	CapFetchPost     Capability = "fetch_post"
	CapPublish       Capability = "publish"
	CapReply         Capability = "reply"
	CapFollow        Capability = "follow"
	CapLike          Capability = "like"
	CapEmojiReaction Capability = "emoji_reaction"
	CapRepost        Capability = "repost"
	CapQuote         Capability = "quote"
	CapEdit          Capability = "edit"
	CapDelete        Capability = "delete"
	CapSearch        Capability = "search"
	CapPoll          Capability = "poll"
)

// AllCapabilities is the canonical capability list, in display order.
var AllCapabilities = []Capability{
	CapFetchProfile, CapFetchPost, CapPublish, CapReply, CapFollow,
	CapLike, CapEmojiReaction, CapRepost, CapQuote, CapEdit, CapDelete,
	CapSearch, CapPoll,
}

// SupportLevel describes how well a protocol supports a capability.
type SupportLevel string

const (
	SupportFull        SupportLevel = "full"
	SupportPartial     SupportLevel = "partial"
	SupportUnsupported SupportLevel = "unsupported"
)

// CapabilitySet is an adapter's declaration of what it can do.
type CapabilitySet struct {
	Protocol     model.Protocol              `json:"protocol"`
	DisplayName  string                      `json:"display_name"`
	Supports     map[Capability]SupportLevel `json:"supports"`
	Visibilities []model.Visibility          `json:"visibilities"`
	Notes        map[Capability]string       `json:"notes,omitempty"`
}

// Level returns the support level for cap; undeclared capabilities are
// treated as unsupported.
func (c CapabilitySet) Level(cap Capability) SupportLevel {
	if c.Supports == nil {
		return SupportUnsupported
	}
	if l, ok := c.Supports[cap]; ok && l != "" {
		return l
	}
	return SupportUnsupported
}

// SupportsVisibility reports whether the protocol can faithfully represent v.
func (c CapabilitySet) SupportsVisibility(v model.Visibility) bool {
	for _, s := range c.Visibilities {
		if s == v {
			return true
		}
	}
	return false
}

// Adapter bridges KNOTIA to one external protocol.
type Adapter interface {
	Protocol() model.Protocol
	Capabilities(ctx context.Context) (CapabilitySet, error)

	FetchProfile(ctx context.Context, identifier string) (*RemoteProfile, error)
	FetchPost(ctx context.Context, objectID string) (*RemotePost, error)

	Publish(ctx context.Context, req PublishRequest) (*DeliveryResult, error)
	Follow(ctx context.Context, req FollowRequest) (*DeliveryResult, error)
	Like(ctx context.Context, req LikeRequest) (*DeliveryResult, error)
	React(ctx context.Context, req ReactRequest) (*DeliveryResult, error)
	Repost(ctx context.Context, req RepostRequest) (*DeliveryResult, error)
	Delete(ctx context.Context, req DeleteRequest) (*DeliveryResult, error)
}

// ProofVerifier is an optional interface implemented by adapters that can
// verify ownership of an external identity for account linking.
type ProofVerifier interface {
	VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error
}

// Sentinel errors returned (wrapped) by adapters.
var (
	ErrNotImplemented        = errors.New("adapter: operation not implemented")
	ErrCapabilityUnsupported = errors.New("adapter: capability unsupported")
	ErrVisibilityUnsupported = errors.New("adapter: visibility unsupported")
	ErrNotFound              = errors.New("adapter: not found")
	ErrUnauthorized          = errors.New("adapter: unauthorized")
	ErrInvalidInput          = errors.New("adapter: invalid input")
)

// CapabilityError reports an unsupported capability or visibility.
type CapabilityError struct {
	Protocol   model.Protocol
	Capability Capability
	Visibility model.Visibility
	Reason     string
}

func (e *CapabilityError) Error() string {
	if e.Capability == "" {
		return fmt.Sprintf("adapter %s: %s", e.Protocol, e.Reason)
	}
	return fmt.Sprintf("adapter %s: capability %s unsupported: %s", e.Protocol, e.Capability, e.Reason)
}

func (e *CapabilityError) Unwrap() error {
	if e.Visibility != "" {
		return ErrVisibilityUnsupported
	}
	return ErrCapabilityUnsupported
}

// ExternalRef is a reference to a remote actor or object.
type ExternalRef struct {
	Protocol   model.Protocol `json:"protocol"`
	Identifier string         `json:"identifier"`
	Instance   string         `json:"instance,omitempty"`
}

// RemoteProfile is a profile fetched from an external protocol.
type RemoteProfile struct {
	Protocol    model.Protocol  `json:"protocol"`
	ID          string          `json:"id"`
	Handle      string          `json:"handle,omitempty"`
	DisplayName string          `json:"display_name,omitempty"`
	Bio         string          `json:"bio,omitempty"`
	AvatarURL   string          `json:"avatar_url,omitempty"`
	Instance    string          `json:"instance,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

// RemotePost is a post fetched from an external protocol.
type RemotePost struct {
	Protocol           model.Protocol       `json:"protocol"`
	ObjectID           string               `json:"object_id"`
	Author             RemoteProfile        `json:"author"`
	Content            string               `json:"content"`
	ContentWarning     string               `json:"content_warning,omitempty"`
	Visibility         model.Visibility     `json:"visibility"`
	CreatedAt          time.Time            `json:"created_at"`
	InReplyTo          string               `json:"in_reply_to,omitempty"`
	QuotedPostID       string               `json:"quoted_post_id,omitempty"`
	Attachments        []model.Attachment   `json:"attachments,omitempty"`
	Tags               []model.Tag          `json:"tags,omitempty"`
	Mentions           []string             `json:"mentions,omitempty"`
	Community          *model.CommunityInfo `json:"community,omitempty"`
	SignatureReference string               `json:"signature_reference,omitempty"`
	Raw                json.RawMessage      `json:"-"`
}

// PublishRequest asks an adapter to publish a post. Replies use Publish with
// InReplyTo set.
type PublishRequest struct {
	Actor          model.Author       `json:"actor"`
	Content        string             `json:"content"`
	ContentWarning string             `json:"content_warning,omitempty"`
	Visibility     model.Visibility   `json:"visibility"`
	InReplyTo      *ExternalRef       `json:"in_reply_to,omitempty"`
	Quoted         *ExternalRef       `json:"quoted,omitempty"`
	Attachments    []model.Attachment `json:"attachments,omitempty"`
	Tags           []model.Tag        `json:"tags,omitempty"`
	Mentions       []string           `json:"mentions,omitempty"`
	IdempotencyKey string             `json:"idempotency_key,omitempty"`
}

// FollowRequest asks an adapter to follow a remote actor.
type FollowRequest struct {
	Actor  model.Author `json:"actor"`
	Target ExternalRef  `json:"target"`
}

// LikeRequest asks an adapter to send a like.
type LikeRequest struct {
	Actor  model.Author `json:"actor"`
	Target ExternalRef  `json:"target"`
}

// ReactRequest asks an adapter to send an emoji reaction.
type ReactRequest struct {
	Actor    model.Author `json:"actor"`
	Target   ExternalRef  `json:"target"`
	Emoji    string       `json:"emoji"`
	EmojiURL string       `json:"emoji_url,omitempty"`
}

// RepostRequest asks an adapter to repost / announce an object.
type RepostRequest struct {
	Actor  model.Author `json:"actor"`
	Target ExternalRef  `json:"target"`
}

// DeleteRequest asks an adapter to delete a previously published object.
type DeleteRequest struct {
	Actor  model.Author `json:"actor"`
	Target ExternalRef  `json:"target"`
}

// DeliveryResult is returned by adapter write operations.
type DeliveryResult struct {
	Protocol  model.Protocol  `json:"protocol"`
	ObjectID  string          `json:"object_id,omitempty"`
	Delivered bool            `json:"delivered"`
	Partial   bool            `json:"partial,omitempty"`
	Note      string          `json:"note,omitempty"`
	Raw       json.RawMessage `json:"-"`
}

// Registry holds the registered adapters, keyed by protocol, preserving
// registration order for display.
type Registry struct {
	mu       sync.RWMutex
	adapters map[model.Protocol]Adapter
	order    []model.Protocol
}

// NewRegistry creates a registry with the given adapters registered.
func NewRegistry(adapters ...Adapter) *Registry {
	r := &Registry{adapters: make(map[model.Protocol]Adapter)}
	for _, a := range adapters {
		if a != nil {
			r.Register(a)
		}
	}
	return r
}

// Register adds or replaces an adapter for its protocol.
func (r *Registry) Register(a Adapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := a.Protocol()
	if _, exists := r.adapters[p]; !exists {
		r.order = append(r.order, p)
	}
	r.adapters[p] = a
}

// Unregister removes the adapter for protocol p, if present.
func (r *Registry) Unregister(p model.Protocol) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.adapters[p]; !ok {
		return
	}
	delete(r.adapters, p)
	kept := r.order[:0]
	for _, existing := range r.order {
		if existing != p {
			kept = append(kept, existing)
		}
	}
	r.order = kept
}

// Get returns the adapter registered for protocol p.
func (r *Registry) Get(p model.Protocol) (Adapter, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.adapters[p]
	return a, ok
}

// Protocols returns registered protocols in registration order.
func (r *Registry) Protocols() []model.Protocol {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.Protocol, len(r.order))
	copy(out, r.order)
	return out
}

// Adapters returns registered adapters sorted by protocol name.
func (r *Registry) Adapters() []Adapter {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Adapter, 0, len(r.adapters))
	for _, a := range r.adapters {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Protocol() < out[j].Protocol()
	})
	return out
}
