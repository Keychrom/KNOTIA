package interop

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

// ObjectMapper converts remote objects into the common model while preserving
// provenance, and builds external references for outbound operations.
type ObjectMapper struct {
	clock func() time.Time
}

// NewObjectMapper creates a mapper using clock for received timestamps.
func NewObjectMapper(clock func() time.Time) *ObjectMapper {
	if clock == nil {
		clock = time.Now
	}
	return &ObjectMapper{clock: clock}
}

// CanonicalRemoteID derives a deterministic KNOTIA identifier for a remote
// object from its protocol and source object ID.
func CanonicalRemoteID(protocol model.Protocol, sourceObjectID string) string {
	sum := sha256.Sum256([]byte(string(protocol) + ":" + sourceObjectID))
	return "urn:knotia:object:" + hex.EncodeToString(sum[:16])
}

// AuthorFromAccount converts a local account to an Author.
func (m *ObjectMapper) AuthorFromAccount(a *model.Account) model.Author {
	return model.AuthorFromAccount(a)
}

// AuthorFromProfile converts a remote profile to an Author.
func (m *ObjectMapper) AuthorFromProfile(p *adapter.RemoteProfile) model.Author {
	if p == nil {
		return model.Author{}
	}
	return model.Author{
		Protocol:    p.Protocol,
		ID:          p.ID,
		Handle:      p.Handle,
		DisplayName: p.DisplayName,
		AvatarURL:   p.AvatarURL,
		Instance:    p.Instance,
	}
}

// PostFromRemote maps a remote post into the common model. The raw payload is
// retained internally; the external object is never rewritten as native.
func (m *ObjectMapper) PostFromRemote(rp *adapter.RemotePost) model.Post {
	now := m.clock()
	author := m.AuthorFromProfile(&rp.Author)
	if author.Protocol == "" {
		author.Protocol = rp.Protocol
	}
	if author.ID == "" {
		author.ID = rp.Author.ID
	}
	canonicalID := CanonicalRemoteID(rp.Protocol, rp.ObjectID)

	createdAt := rp.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	visibility := rp.Visibility
	if !visibility.Valid() {
		visibility = model.VisibilityPublic
	}

	post := model.Post{
		ID:             canonicalID,
		Author:         author,
		Content:        rp.Content,
		ContentWarning: rp.ContentWarning,
		Visibility:     visibility,
		CreatedAt:      createdAt,
		Attachments:    append([]model.Attachment(nil), rp.Attachments...),
		Tags:           append([]model.Tag(nil), rp.Tags...),
		Mentions:       append([]string(nil), rp.Mentions...),
		Source: model.Source{
			Protocol:           rp.Protocol,
			CanonicalObjectID:  canonicalID,
			SourceObjectID:     rp.ObjectID,
			SourceAuthorID:     author.ID,
			SourceInstance:     rp.Author.Instance,
			OriginalTimestamp:  createdAt,
			ReceivedTimestamp:  now,
			SignatureReference: rp.SignatureReference,
		},
	}
	if rp.InReplyTo != "" {
		post.InReplyTo = CanonicalRemoteID(rp.Protocol, rp.InReplyTo)
	}
	if rp.QuotedPostID != "" {
		post.QuotedPostID = CanonicalRemoteID(rp.Protocol, rp.QuotedPostID)
	}
	if rp.Community != nil {
		cp := *rp.Community
		post.Community = &cp
	}
	if rp.Raw != nil {
		post.Original = append([]byte(nil), rp.Raw...)
	}
	return post
}

// RemoteRef builds the external reference used to address a remote post or
// its author in outbound adapter calls.
func (m *ObjectMapper) RemoteRef(p *model.Post) adapter.ExternalRef {
	ref := adapter.ExternalRef{
		Protocol:   p.Source.Protocol,
		Identifier: p.Source.SourceObjectID,
		Instance:   p.Source.SourceInstance,
	}
	if ref.Identifier == "" {
		ref.Identifier = p.ID
	}
	return ref
}

// AuthorRef builds an external reference for a remote author.
func (m *ObjectMapper) AuthorRef(a model.Author, instance string) adapter.ExternalRef {
	return adapter.ExternalRef{
		Protocol:   a.Protocol,
		Identifier: a.ID,
		Instance:   instance,
	}
}

// InstanceFromHandle extracts the host part of a handle such as
// "@user@mastodon.social".
func InstanceFromHandle(handle string) string {
	h := strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if i := strings.LastIndex(h, "@"); i >= 0 && i+1 < len(h) {
		return strings.ToLower(h[i+1:])
	}
	return ""
}
