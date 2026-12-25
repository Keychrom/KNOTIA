package interop

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// BridgeNoteDeleter is implemented by adapters that can publish a Nostr NIP-09
// kind 5 deletion event signed with the instance bridge key.
type BridgeNoteDeleter interface {
	BridgeInfo() (configured bool, pubkey, npub string)
	PublishBridgeDeletion(ctx context.Context, eventIDs []string) (eventID string, accepted, total int, err error)
}

// UndoReactionFederation is implemented by KNP/ActivityPub federation
// services that can retract a previously delivered reaction (Unlike,
// Undo EmojiReact or Undo Announce).
type UndoReactionFederation interface {
	DeliverReactionUndo(ctx context.Context, account *model.Account, target model.Post, kind, emoji, activityID string) *model.Delivery
}

// Router routes user operations to local storage or to the appropriate
// protocol adapter, enforcing capability and privacy rules and recording
// delivery attempts.
type Router struct {
	store    *store.Memory
	registry *adapter.Registry
	caps     *CapabilityManager
	resolver *IdentityResolver
	mapper   *ObjectMapper
	domain   string
	clock    func() time.Time
	native   NativeFederation
	apub     ActivityPubFederation
}

// NewRouter creates an activity router.
func NewRouter(
	st *store.Memory,
	registry *adapter.Registry,
	caps *CapabilityManager,
	resolver *IdentityResolver,
	mapper *ObjectMapper,
	domain string,
	clock func() time.Time,
) *Router {
	if clock == nil {
		clock = time.Now
	}
	return &Router{
		store:    st,
		registry: registry,
		caps:     caps,
		resolver: resolver,
		mapper:   mapper,
		domain:   domain,
		clock:    clock,
	}
}

// Adapter returns the adapter registered for protocol p.
func (r *Router) Adapter(p model.Protocol) (adapter.Adapter, bool) {
	return r.registry.Get(p)
}

// MapRemotePost maps a remote post fetched on demand into the common model,
// preserving its provenance.
func (r *Router) MapRemotePost(rp *adapter.RemotePost) model.Post {
	return r.mapper.PostFromRemote(rp)
}

// SetNativeFederation wires KNP delivery into the router.
func (r *Router) SetNativeFederation(f NativeFederation) {
	r.native = f
}

// SetActivityPubFederation wires outbound ActivityPub delivery (native posts
// to remote ActivityPub followers) into the router.
func (r *Router) SetActivityPubFederation(f ActivityPubFederation) {
	r.apub = f
}

// isLocalPost reports whether p is hosted on this KNOTIA instance. Posts
// imported from other KNOTIA instances use the native protocol too, but carry
// the remote instance in Source.SourceInstance and have no LocalAccountID.
func (r *Router) isLocalPost(p *model.Post) bool {
	if p.Source.Protocol != model.ProtocolKnotia {
		return false
	}
	if p.Author.LocalAccountID != "" {
		return true
	}
	return p.Source.SourceInstance == "" || p.Source.SourceInstance == r.domain
}

// PublishInput describes a new native post.
// MaxContentWarningRunes is the maximum length of a post content warning.
const MaxContentWarningRunes = 300

// NormalizeContentWarning trims and validates a content warning (CW) label.
func NormalizeContentWarning(raw string) (string, error) {
	cw := strings.TrimSpace(raw)
	if utf8.RuneCountInString(cw) > MaxContentWarningRunes {
		return "", fmt.Errorf("%w: content warning is too long (max %d characters)", ErrInvalidInput, MaxContentWarningRunes)
	}
	return cw, nil
}

type PublishInput struct {
	Content        string
	ContentWarning string
	Visibility     model.Visibility
	Attachments    []model.Attachment
	Tags           []model.Tag
	Mentions       []string
	QuotedPostID   string
	Poll           *model.Poll
	// Targets optionally restricts where a new post is delivered. Empty means
	// the legacy behavior (KNOTIA native, linked identities, ActivityPub).
	Targets []string
}

var publishTargets = map[string]bool{
	"knotia": true, "activitypub": true, "nostr": true,
	"atproto": true, "concrnt": true, "matrix": true,
}

func parsePublishTargets(raw []string) (map[string]bool, bool, error) {
	if len(raw) == 0 {
		return nil, true, nil
	}
	set := make(map[string]bool, len(raw))
	for _, item := range raw {
		target := strings.ToLower(strings.TrimSpace(item))
		if target == "" {
			continue
		}
		if !publishTargets[target] {
			return nil, false, fmt.Errorf("%w: unknown post target %q", ErrInvalidInput, item)
		}
		set[target] = true
	}
	if len(set) == 0 {
		return nil, true, nil
	}
	return set, false, nil
}

// PublishResult is returned by CreatePost, EditPost and Reply.
type PublishResult struct {
	Post       model.Post       `json:"post"`
	Deliveries []model.Delivery `json:"deliveries"`
}

// EditInput describes an edit to an existing native post. Nil fields keep the
// current value.
type EditInput struct {
	Content        string
	ContentWarning *string
	Attachments    *[]model.Attachment
	Poll           *model.Poll
}

const (
	maxAttachments      = 4
	maxAttachmentAltLen = 300
	maxAttachmentURLLen = 500
)

// normalizeAttachments validates post attachments. Local uploads must refer
// to existing media owned by accountID; remote URLs must be http(s).
func (r *Router) normalizeAttachments(accountID string, in []model.Attachment) ([]model.Attachment, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > maxAttachments {
		return nil, fmt.Errorf("%w: a post can have at most %d attachments", ErrInvalidInput, maxAttachments)
	}
	out := make([]model.Attachment, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, att := range in {
		rawURL := strings.TrimSpace(att.URL)
		if rawURL == "" {
			return nil, fmt.Errorf("%w: attachment URL is required", ErrInvalidInput)
		}
		if strings.HasPrefix(rawURL, "/media/") {
			id := strings.TrimPrefix(rawURL, "/media/")
			if id == "" || strings.ContainsAny(id, "/\\?#") {
				return nil, fmt.Errorf("%w: invalid media URL %q", ErrInvalidInput, rawURL)
			}
			media, err := r.store.GetMedia(id)
			if err != nil {
				return nil, fmt.Errorf("%w: unknown media %q", ErrInvalidInput, rawURL)
			}
			if media.AccountID != accountID {
				return nil, fmt.Errorf("%w: media does not belong to this account", ErrForbidden)
			}
			att.URL = media.URL()
			att.MediaType = media.ContentType
		} else {
			if len(rawURL) > maxAttachmentURLLen {
				return nil, fmt.Errorf("%w: attachment URL is too long", ErrInvalidInput)
			}
			u, err := url.ParseRequestURI(rawURL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fmt.Errorf("%w: attachment URL must be an uploaded /media/ URL or http(s)", ErrInvalidInput)
			}
		}
		if seen[rawURL] {
			continue
		}
		seen[rawURL] = true
		att.Description = strings.TrimSpace(att.Description)
		if utf8.RuneCountInString(att.Description) > maxAttachmentAltLen {
			return nil, fmt.Errorf("%w: attachment description is too long (max %d characters)", ErrInvalidInput, maxAttachmentAltLen)
		}
		if att.Width < 0 || att.Height < 0 {
			att.Width, att.Height = 0, 0
		}
		out = append(out, att)
	}
	return out, nil
}

// InteractionResult is returned by Like, React, Repost and their removal
// counterparts.
type InteractionResult struct {
	Reaction *model.Reaction `json:"reaction,omitempty"`
	Delivery *model.Delivery `json:"delivery,omitempty"`
	Removed  bool            `json:"removed,omitempty"`
}

// FollowResult is returned by Follow.
type FollowResult struct {
	Follow   *model.Follow   `json:"follow"`
	Delivery *model.Delivery `json:"delivery,omitempty"`
}

// CreatePost stores a native post and fans it out to the author's verified
// linked identities where the target protocol can represent the visibility.
func (r *Router) CreatePost(ctx context.Context, accountID string, in PublishInput) (*PublishResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	if in.Visibility == "" {
		in.Visibility = model.VisibilityPublic
	}
	if !in.Visibility.Valid() {
		return nil, fmt.Errorf("%w: invalid visibility %q", ErrInvalidInput, in.Visibility)
	}
	if in.QuotedPostID != "" {
		quoted, err := r.store.GetPost(in.QuotedPostID)
		if err != nil || quoted.Deleted {
			return nil, ErrNotFound
		}
		// A quote post can never be broader than the post it quotes.
		in.Visibility = model.Narrower(in.Visibility, quoted.Visibility)
	}
	if strings.TrimSpace(in.Content) == "" && len(in.Attachments) == 0 && in.Poll == nil && in.QuotedPostID == "" {
		return nil, fmt.Errorf("%w: post content is empty", ErrInvalidInput)
	}
	contentWarning, err := NormalizeContentWarning(in.ContentWarning)
	if err != nil {
		return nil, err
	}
	attachments, err := r.normalizeAttachments(account.ID, in.Attachments)
	if err != nil {
		return nil, err
	}
	targets, legacyDelivery, err := parsePublishTargets(in.Targets)
	if err != nil {
		return nil, err
	}

	now := r.clock()
	id := model.NewID("post")
	post := model.Post{
		ID:             id,
		Author:         r.mapper.AuthorFromAccount(account),
		Content:        in.Content,
		ContentWarning: contentWarning,
		Visibility:     in.Visibility,
		CreatedAt:      now,
		Attachments:    attachments,
		Tags:           in.Tags,
		Mentions:       in.Mentions,
		QuotedPostID:   in.QuotedPostID,
		Poll:           in.Poll,
		Source: model.Source{
			Protocol:          model.ProtocolKnotia,
			CanonicalObjectID: id,
			SourceObjectID:    id,
			SourceAuthorID:    account.ID,
			SourceInstance:    r.domain,
			OriginalTimestamp: now,
			ReceivedTimestamp: now,
		},
	}
	if err := r.store.CreatePost(&post); err != nil {
		return nil, mapStoreErr(err)
	}

	deliveries := make([]model.Delivery, 0)
	for _, li := range r.store.ListIdentities(account.ID) {
		if !li.Verified {
			continue
		}
		if !legacyDelivery && !targets[string(li.Protocol)] {
			continue
		}
		d := r.deliverPost(ctx, account.ID, li.Protocol, post)
		if d != nil {
			r.store.AddDelivery(*d)
			deliveries = append(deliveries, *d)
		}
	}
	if r.native != nil && (legacyDelivery || targets["knotia"]) {
		deliveries = append(deliveries, r.native.DeliverPost(ctx, account, post, nil)...)
	}
	if r.apub != nil && (legacyDelivery || targets["activitypub"]) {
		deliveries = append(deliveries, r.apub.DeliverPost(ctx, account, post, nil)...)
	}
	return &PublishResult{Post: post, Deliveries: deliveries}, nil
}

// EditPost updates an own native post and propagates the change to remote
// KNOTIA and ActivityPub followers.
func (r *Router) EditPost(ctx context.Context, accountID, postID string, in EditInput) (*PublishResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	existing, err := r.store.GetPost(postID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if existing.Deleted {
		return nil, ErrNotFound
	}
	if !r.isLocalPost(existing) || existing.Author.LocalAccountID != account.ID {
		return nil, ErrForbidden
	}
	contentWarning := existing.ContentWarning
	if in.ContentWarning != nil {
		normalized, err := NormalizeContentWarning(*in.ContentWarning)
		if err != nil {
			return nil, err
		}
		contentWarning = normalized
	}
	attachments := existing.Attachments
	if in.Attachments != nil {
		attachments, err = r.normalizeAttachments(account.ID, *in.Attachments)
		if err != nil {
			return nil, err
		}
	}
	content := in.Content
	poll := existing.Poll
	if in.Poll != nil {
		poll = in.Poll
	}
	if strings.TrimSpace(content) == "" && len(attachments) == 0 && poll == nil {
		return nil, fmt.Errorf("%w: post content is empty", ErrInvalidInput)
	}
	now := r.clock()
	if existing.Content != content || existing.ContentWarning != contentWarning || !sameAttachments(existing.Attachments, attachments) {
		rev := &model.PostRevision{
			ID:             model.NewID("rev"),
			PostID:         existing.ID,
			Content:        existing.Content,
			ContentWarning: existing.ContentWarning,
			Attachments:    append([]model.Attachment(nil), existing.Attachments...),
			Poll:           existing.Poll,
			EditorID:       account.ID,
			CreatedAt:      now,
		}
		if err := r.store.AddPostRevision(rev); err != nil {
			return nil, mapStoreErr(err)
		}
	}
	updated := *existing
	updated.Content = content
	updated.ContentWarning = contentWarning
	updated.Attachments = attachments
	updated.Poll = poll
	updated.Edited = true
	updated.UpdatedAt = &now
	if err := r.store.SavePost(&updated); err != nil {
		return nil, mapStoreErr(err)
	}
	deliveries := make([]model.Delivery, 0)
	if r.native != nil {
		deliveries = append(deliveries, r.native.DeliverUpdate(ctx, account, updated)...)
	}
	if r.apub != nil {
		deliveries = append(deliveries, r.apub.DeliverUpdate(ctx, account, updated)...)
	}
	return &PublishResult{Post: updated, Deliveries: deliveries}, nil
}

// VotePoll records a poll ballot for accountID. Local posts are updated
// directly and the new results are pushed to KNP followers. For poll posts
// hosted on another KNOTIA instance the ballot is stored locally and a Vote
// activity is delivered to the origin instance, which applies it and sends an
// Update back with the authoritative counts. Voting on remote polls from other
// protocols is refused because those protocols do not standardize vote
// delivery.
func (r *Router) VotePoll(ctx context.Context, accountID, postID string, optionIDs []string) (*PublishResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	post, err := r.store.GetPost(postID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if post.Deleted {
		return nil, ErrNotFound
	}
	if post.Poll == nil {
		return nil, fmt.Errorf("%w: post has no poll", ErrInvalidInput)
	}
	if r.isLocalPost(post) {
		updated, err := r.store.VotePoll(post.ID, account.ID, optionIDs, r.clock())
		if err != nil {
			return nil, mapStoreErr(err)
		}
		deliveries := make([]model.Delivery, 0)
		if r.native != nil {
			deliveries = append(deliveries, r.native.DeliverUpdate(ctx, account, *updated)...)
		}
		return &PublishResult{Post: *updated, Deliveries: deliveries}, nil
	}
	if post.Source.Protocol != model.ProtocolKnotia {
		return nil, &CapabilityError{
			Protocol:   post.Source.Protocol,
			Capability: adapter.CapPoll,
			Reason:     "federated poll voting is not supported for this protocol",
		}
	}
	updated, err := r.store.VotePoll(post.ID, account.ID, optionIDs, r.clock())
	if err != nil {
		return nil, mapStoreErr(err)
	}
	deliveries := make([]model.Delivery, 0, 1)
	if r.native != nil {
		if d := r.native.DeliverVote(ctx, account, *post, optionIDs); d != nil {
			deliveries = append(deliveries, *d)
		}
	}
	return &PublishResult{Post: *updated, Deliveries: deliveries}, nil
}

// protocol p. Capability and privacy refusals are recorded as refused.
func (r *Router) deliverPost(ctx context.Context, accountID string, p model.Protocol, post model.Post) *model.Delivery {
	now := r.clock()
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  accountID,
		PostID:     post.ID,
		Protocol:   p,
		Capability: string(adapter.CapPublish),
		Target:     p.DisplayName(),
		CreatedAt:  now,
	}
	if err := r.caps.Require(ctx, p, adapter.CapPublish, post.Visibility); err != nil {
		d.Status = model.DeliveryRefused
		d.Reason = err.Error()
		return d
	}
	if post.Poll != nil {
		d.Status = model.DeliveryRefused
		d.Reason = p.DisplayName() + " does not support polls"
		return d
	}
	a, ok := r.registry.Get(p)
	if !ok {
		d.Status = model.DeliveryRefused
		d.Reason = "no adapter registered for this protocol"
		return d
	}
	var quotedRef *adapter.ExternalRef
	if post.QuotedPostID != "" {
		if target, err := r.store.GetPost(post.QuotedPostID); err == nil && !target.Deleted &&
			target.Source.Protocol == p && target.Source.SourceObjectID != "" {
			ref := adapter.ExternalRef{
				Protocol:   p,
				Identifier: target.Source.SourceObjectID,
				Instance:   target.Source.SourceInstance,
			}
			quotedRef = &ref
		}
	}
	res, err := a.Publish(ctx, adapter.PublishRequest{
		Actor:          post.Author,
		Content:        post.Content,
		ContentWarning: post.ContentWarning,
		Visibility:     post.Visibility,
		Attachments:    post.Attachments,
		Tags:           post.Tags,
		Mentions:       post.Mentions,
		Quoted:         quotedRef,
		IdempotencyKey: post.ID,
	})
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		return d
	}
	applyDeliveryResult(d, res)
	return d
}

// Reply creates a reply to targetPostID. Replies to native posts stay local
// and inherit the narrower visibility; replies to remote posts are delivered
// through the target's protocol adapter.
func (r *Router) Reply(ctx context.Context, accountID, targetPostID, content, visibility string) (*PublishResult, error) {
	return r.ReplyWithWarning(ctx, accountID, targetPostID, content, visibility, "")
}

// ReplyWithWarning creates a native reply with an optional content warning.
func (r *Router) ReplyWithWarning(ctx context.Context, accountID, targetPostID, content, visibility, contentWarning string) (*PublishResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("%w: reply content is empty", ErrInvalidInput)
	}
	normalizedCW, err := NormalizeContentWarning(contentWarning)
	if err != nil {
		return nil, err
	}
	contentWarning = normalizedCW
	target, err := r.store.GetPost(targetPostID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if target.Deleted {
		return nil, ErrNotFound
	}
	reqVis := model.Visibility(visibility)
	if reqVis == "" {
		reqVis = model.VisibilityPublic
	}
	if !reqVis.Valid() {
		return nil, fmt.Errorf("%w: invalid visibility %q", ErrInvalidInput, visibility)
	}
	// A reply can never be broader than the post it replies to.
	effectiveVis := model.Narrower(reqVis, target.Visibility)

	now := r.clock()
	author := r.mapper.AuthorFromAccount(account)
	id := model.NewID("post")

	if r.isLocalPost(target) {
		post := model.Post{
			ID:             id,
			Author:         author,
			Content:        content,
			ContentWarning: contentWarning,
			Visibility:     effectiveVis,
			CreatedAt:      now,
			InReplyTo:      target.ID,
			Source: model.Source{
				Protocol:          model.ProtocolKnotia,
				CanonicalObjectID: id,
				SourceObjectID:    id,
				SourceAuthorID:    account.ID,
				SourceInstance:    r.domain,
				OriginalTimestamp: now,
				ReceivedTimestamp: now,
			},
		}
		if err := r.store.CreatePost(&post); err != nil {
			return nil, mapStoreErr(err)
		}
		if recipient := target.Author.LocalAccountID; recipient != "" && recipient != account.ID {
			r.store.AddNotification(&model.Notification{
				ID:        model.NewID("notif"),
				AccountID: recipient,
				Type:      model.NotificationReply,
				PostID:    post.ID,
				Actor:     author,
				Summary:   "replied to your post",
				CreatedAt: now,
			})
		}
		deliveries := make([]model.Delivery, 0)
		if r.native != nil {
			deliveries = append(deliveries, r.native.DeliverPost(ctx, account, post, target)...)
		}
		if r.apub != nil {
			deliveries = append(deliveries, r.apub.DeliverPost(ctx, account, post, target)...)
		}
		return &PublishResult{Post: post, Deliveries: deliveries}, nil
	}

	// Reply to a post hosted on another KNOTIA instance: deliver over KNP.
	if target.Source.Protocol == model.ProtocolKnotia && r.native != nil {
		post := model.Post{
			ID:             id,
			Author:         author,
			Content:        content,
			ContentWarning: contentWarning,
			Visibility:     effectiveVis,
			CreatedAt:      now,
			InReplyTo:      target.ID,
			Source: model.Source{
				Protocol:          model.ProtocolKnotia,
				CanonicalObjectID: id,
				SourceObjectID:    id,
				SourceAuthorID:    account.ID,
				SourceInstance:    r.domain,
				OriginalTimestamp: now,
				ReceivedTimestamp: now,
			},
		}
		if err := r.store.CreatePost(&post); err != nil {
			return nil, mapStoreErr(err)
		}
		deliveries := r.native.DeliverPost(ctx, account, post, target)
		return &PublishResult{Post: post, Deliveries: deliveries}, nil
	}

	// Reply to a post hosted on another ActivityPub server.
	if target.Source.Protocol == model.ProtocolActivityPub && r.apub != nil {
		post := model.Post{
			ID:             id,
			Author:         author,
			Content:        content,
			ContentWarning: contentWarning,
			Visibility:     effectiveVis,
			CreatedAt:      now,
			InReplyTo:      target.ID,
			Source: model.Source{
				Protocol:          model.ProtocolKnotia,
				CanonicalObjectID: id,
				SourceObjectID:    id,
				SourceAuthorID:    account.ID,
				SourceInstance:    r.domain,
				OriginalTimestamp: now,
				ReceivedTimestamp: now,
			},
		}
		if err := r.store.CreatePost(&post); err != nil {
			return nil, mapStoreErr(err)
		}
		deliveries := make([]model.Delivery, 0, 1)
		if d := r.apub.DeliverReply(ctx, account, post, *target); d != nil {
			deliveries = append(deliveries, *d)
		}
		return &PublishResult{Post: post, Deliveries: deliveries}, nil
	}

	protocol := target.Source.Protocol
	deliveries := make([]model.Delivery, 0, 1)
	ref := r.mapper.RemoteRef(target)
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  accountID,
		Protocol:   protocol,
		Capability: string(adapter.CapReply),
		Target:     ref.Identifier,
		CreatedAt:  now,
	}
	if err := r.caps.Require(ctx, protocol, adapter.CapReply, effectiveVis); err != nil {
		d.Status = model.DeliveryRefused
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	a, ok := r.registry.Get(protocol)
	if !ok {
		d.Status = model.DeliveryRefused
		d.Reason = "no adapter registered for this protocol"
		r.store.AddDelivery(*d)
		return nil, &CapabilityError{Protocol: protocol, Capability: adapter.CapReply, Reason: d.Reason}
	}
	res, err := a.Publish(ctx, adapter.PublishRequest{
		Actor:          author,
		Content:        content,
		ContentWarning: contentWarning,
		Visibility:     effectiveVis,
		InReplyTo:      &ref,
		IdempotencyKey: id,
	})
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	applyDeliveryResult(d, res)
	r.store.AddDelivery(*d)
	deliveries = append(deliveries, *d)

	// Local record of the cross-protocol reply.
	post := model.Post{
		ID:         id,
		Author:     author,
		Content:    content,
		Visibility: effectiveVis,
		CreatedAt:  now,
		InReplyTo:  target.ID,
		Source: model.Source{
			Protocol:          model.ProtocolKnotia,
			CanonicalObjectID: id,
			SourceObjectID:    res.ObjectID,
			SourceAuthorID:    account.ID,
			SourceInstance:    r.domain,
			OriginalTimestamp: now,
			ReceivedTimestamp: now,
		},
	}
	if err := r.store.CreatePost(&post); err != nil {
		return nil, mapStoreErr(err)
	}
	return &PublishResult{Post: post, Deliveries: deliveries}, nil
}

// Like sends a like for postID. On native posts it is stored locally; on
// remote posts it is delegated to the target's protocol adapter.
func (r *Router) Like(ctx context.Context, accountID, postID string) (*InteractionResult, error) {
	return r.react(ctx, accountID, postID, model.ReactionKindLike, "")
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// resolveCustomEmoji maps a catalog shortcode (bare or colon-wrapped) to its
// canonical ":shortcode:" form and image URL. Non-catalog input is returned
// unchanged with an empty URL.
func (r *Router) resolveCustomEmoji(emoji string) (string, string) {
	trimmed := strings.TrimSpace(emoji)
	if trimmed == "" {
		return "", ""
	}
	code := strings.ToLower(strings.Trim(trimmed, ":"))
	if code == "" {
		return trimmed, ""
	}
	entry, err := r.store.GetCustomEmoji(code)
	if err != nil || !entry.Enabled {
		return trimmed, ""
	}
	return ":" + entry.Shortcode + ":", entry.URL
}

// React sends an emoji reaction for postID. If the target protocol does not
// support emoji reactions but supports likes, the reaction is delegated as a
// Like and marked lossy (the emoji is preserved on the local record).
func (r *Router) React(ctx context.Context, accountID, postID, emoji string) (*InteractionResult, error) {
	emoji = strings.TrimSpace(emoji)
	if emoji == "" {
		return r.react(ctx, accountID, postID, model.ReactionKindLike, "")
	}
	return r.react(ctx, accountID, postID, model.ReactionKindEmoji, emoji)
}

// Repost reposts postID.
func (r *Router) Repost(ctx context.Context, accountID, postID string) (*InteractionResult, error) {
	return r.react(ctx, accountID, postID, model.ReactionKindRepost, "")
}

// Unlike removes the account's like from postID and retracts it on federated
// targets that support Undo. It is idempotent: removing a missing like is a
// no-op.
func (r *Router) Unlike(ctx context.Context, accountID, postID string) (*InteractionResult, error) {
	return r.unreact(ctx, accountID, postID, model.ReactionKindLike, "")
}

// Unreact removes the account's emoji reaction for postID.
func (r *Router) Unreact(ctx context.Context, accountID, postID, emoji string) (*InteractionResult, error) {
	emoji = strings.TrimSpace(emoji)
	if emoji == "" {
		return r.Unlike(ctx, accountID, postID)
	}
	return r.unreact(ctx, accountID, postID, model.ReactionKindEmoji, emoji)
}

// Unrepost removes the account's repost from postID.
func (r *Router) Unrepost(ctx context.Context, accountID, postID string) (*InteractionResult, error) {
	return r.unreact(ctx, accountID, postID, model.ReactionKindRepost, "")
}

func (r *Router) unreact(ctx context.Context, accountID, postID, kind, emoji string) (*InteractionResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	target, err := r.store.GetPost(postID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if target.Deleted {
		return nil, ErrNotFound
	}
	author := r.mapper.AuthorFromAccount(account)
	candidates := []string{emoji}
	if kind == model.ReactionKindEmoji && emoji != "" {
		if canonical, _ := r.resolveCustomEmoji(emoji); canonical != "" && canonical != emoji {
			candidates = append(candidates, canonical)
		}
		if !strings.HasPrefix(emoji, ":") {
			colon := ":" + strings.ToLower(strings.TrimSpace(emoji)) + ":"
			if colon != emoji && !containsString(candidates, colon) {
				candidates = append(candidates, colon)
			}
		}
	}
	var existing *model.Reaction
	for _, rec := range r.store.ListReactions(target.ID) {
		if rec.Kind != kind || !containsString(candidates, rec.Emoji) {
			continue
		}
		if rec.Actor.ID == author.ID || rec.Actor.LocalAccountID == account.ID {
			cp := rec
			existing = &cp
			break
		}
	}
	if existing == nil {
		return &InteractionResult{Removed: false}, nil
	}
	removed := r.store.RemoveReactionByID(existing.ID)
	if removed == nil {
		return &InteractionResult{Removed: false}, nil
	}
	result := &InteractionResult{Reaction: removed, Removed: true}

	// Retract the reaction on the remote platform where it was delivered.
	if r.isLocalPost(target) {
		return result, nil
	}
	if target.Source.Protocol == model.ProtocolKnotia && r.native != nil {
		if undo, ok := r.native.(UndoReactionFederation); ok {
			result.Delivery = undo.DeliverReactionUndo(ctx, account, *target, kind, emoji, existing.SourceObjectID)
		}
		return result, nil
	}
	if target.Source.Protocol == model.ProtocolActivityPub && r.apub != nil {
		if undo, ok := r.apub.(UndoReactionFederation); ok {
			result.Delivery = undo.DeliverReactionUndo(ctx, account, *target, kind, emoji, existing.SourceObjectID)
		}
		return result, nil
	}
	// Other adapters/plugins: remove the local record only. Protocol-specific
	// clients (for example Nostr browser signing) retract remotely themselves.
	return result, nil
}

func (r *Router) react(ctx context.Context, accountID, postID, kind, emoji string) (*InteractionResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	target, err := r.store.GetPost(postID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	if target.Deleted {
		return nil, ErrNotFound
	}
	now := r.clock()
	author := r.mapper.AuthorFromAccount(account)
	emojiURL := ""
	if kind == model.ReactionKindEmoji {
		emoji, emojiURL = r.resolveCustomEmoji(emoji)
	}

	// Native target on this instance: store locally.
	if r.isLocalPost(target) {
		rec := model.Reaction{
			ID:           model.NewID("reaction"),
			PostID:       target.ID,
			Actor:        author,
			Kind:         kind,
			Emoji:        emoji,
			EmojiURL:     emojiURL,
			OriginalKind: kind,
			Protocol:     model.ProtocolKnotia,
			CreatedAt:    now,
		}
		stored, created := r.store.AddReaction(&rec)
		if created {
			r.notifyInteraction(target, account.ID, author, kind, emoji, now)
		}
		return &InteractionResult{Reaction: stored}, nil
	}

	// Remote KNOTIA target (another KNP instance): deliver over KNP.
	if target.Source.Protocol == model.ProtocolKnotia && r.native != nil {
		d := r.native.DeliverReaction(ctx, account, *target, kind, emoji)
		originalKind := kind
		if emoji != "" {
			originalKind = kind + ":" + emoji
		}
		rec := model.Reaction{
			ID:           model.NewID("reaction"),
			PostID:       target.ID,
			Actor:        author,
			Kind:         kind,
			Emoji:        emoji,
			EmojiURL:     emojiURL,
			OriginalKind: originalKind,
			Protocol:     model.ProtocolKnotia,
			Delegated:    true,
			CreatedAt:    now,
		}
		if d != nil && d.Status == model.DeliveryDelivered {
			rec.SourceObjectID = d.RemoteObjectID
		}
		stored, _ := r.store.AddReaction(&rec)
		return &InteractionResult{Reaction: stored, Delivery: d}, nil
	}

	// Remote ActivityPub target: deliver Like / EmojiReact / Announce via the
	// ActivityPub federation service.
	if target.Source.Protocol == model.ProtocolActivityPub && r.apub != nil {
		d := r.apub.DeliverReaction(ctx, account, *target, kind, emoji)
		originalKind := kind
		if emoji != "" {
			originalKind = kind + ":" + emoji
		}
		rec := model.Reaction{
			ID: model.NewID("reaction"), PostID: target.ID, Actor: author, Kind: kind, Emoji: emoji,
			EmojiURL: emojiURL, OriginalKind: originalKind, Protocol: model.ProtocolActivityPub, Delegated: true, CreatedAt: now,
		}
		if d != nil && d.Status == model.DeliveryDelivered {
			rec.SourceObjectID = d.RemoteObjectID
		}
		stored, _ := r.store.AddReaction(&rec)
		return &InteractionResult{Reaction: stored, Delivery: d}, nil
	}

	// Remote target: delegate to the target's protocol adapter.
	protocol := target.Source.Protocol
	ref := r.mapper.RemoteRef(target)
	effectiveKind := kind
	lossy := false
	capability := adapter.CapLike
	switch kind {
	case model.ReactionKindEmoji:
		capability = adapter.CapEmojiReaction
	case model.ReactionKindRepost:
		capability = adapter.CapRepost
	}

	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  accountID,
		Protocol:   protocol,
		Capability: string(capability),
		Target:     ref.Identifier,
		CreatedAt:  now,
	}
	if err := r.caps.Require(ctx, protocol, capability, target.Visibility); err != nil {
		// Lossy fallback: emoji reaction → like when the protocol supports like.
		if kind == model.ReactionKindEmoji {
			if likeErr := r.caps.Require(ctx, protocol, adapter.CapLike, target.Visibility); likeErr == nil {
				effectiveKind = model.ReactionKindLike
				lossy = true
				capability = adapter.CapLike
				d.Capability = string(capability)
				d.Lossy = true
			} else {
				d.Status = model.DeliveryRefused
				d.Reason = err.Error()
				r.store.AddDelivery(*d)
				return nil, err
			}
		} else {
			d.Status = model.DeliveryRefused
			d.Reason = err.Error()
			r.store.AddDelivery(*d)
			return nil, err
		}
	}

	a, ok := r.registry.Get(protocol)
	if !ok {
		d.Status = model.DeliveryRefused
		d.Reason = "no adapter registered for this protocol"
		r.store.AddDelivery(*d)
		return nil, &CapabilityError{Protocol: protocol, Capability: capability, Reason: d.Reason}
	}

	var res *adapter.DeliveryResult
	switch effectiveKind {
	case model.ReactionKindLike:
		res, err = a.Like(ctx, adapter.LikeRequest{Actor: author, Target: ref})
	case model.ReactionKindEmoji:
		res, err = a.React(ctx, adapter.ReactRequest{Actor: author, Target: ref, Emoji: emoji, EmojiURL: emojiURL})
	case model.ReactionKindRepost:
		res, err = a.Repost(ctx, adapter.RepostRequest{Actor: author, Target: ref})
	default:
		err = fmt.Errorf("%w: unknown reaction kind %q", ErrInvalidInput, kind)
	}
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	applyDeliveryResult(d, res)
	r.store.AddDelivery(*d)

	originalKind := kind
	if emoji != "" {
		originalKind = kind + ":" + emoji
	}
	rec := model.Reaction{
		ID:             model.NewID("reaction"),
		PostID:         target.ID,
		Actor:          author,
		Kind:           effectiveKind,
		Emoji:          emoji,
		EmojiURL:       emojiURL,
		OriginalKind:   originalKind,
		Protocol:       protocol,
		SourceObjectID: res.ObjectID,
		Delegated:      true,
		Lossy:          lossy,
		CreatedAt:      now,
	}
	stored, _ := r.store.AddReaction(&rec)
	dCopy := *d
	return &InteractionResult{Reaction: stored, Delivery: &dCopy}, nil
}

func (r *Router) notifyInteraction(target *model.Post, actorAccountID string, actor model.Author, kind, emoji string, now time.Time) {
	recipient := target.Author.LocalAccountID
	if recipient == "" || recipient == actorAccountID {
		return
	}
	notifType := model.NotificationLike
	summary := "liked your post"
	switch kind {
	case model.ReactionKindEmoji:
		notifType = model.NotificationReaction
		summary = "reacted " + emoji + " to your post"
	case model.ReactionKindRepost:
		notifType = model.NotificationRepost
		summary = "reposted your post"
	}
	r.store.AddNotification(&model.Notification{
		ID:        model.NewID("notif"),
		AccountID: recipient,
		Type:      notifType,
		PostID:    target.ID,
		Actor:     actor,
		Summary:   summary,
		CreatedAt: now,
	})
}

// Follow follows a local account (by handle or URN) or a remote actor
// identified by any supported identifier.
func (r *Router) Follow(ctx context.Context, accountID, rawTarget string) (*FollowResult, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	parsed, err := r.resolver.Parse(rawTarget)
	if err != nil {
		return nil, err
	}
	now := r.clock()
	author := r.mapper.AuthorFromAccount(account)

	if parsed.Protocol == model.ProtocolKnotia {
		var target *model.Account
		if strings.HasPrefix(parsed.Identifier, "urn:knotia:") {
			target, err = r.store.GetAccount(parsed.Identifier)
		} else {
			h := parsed.Handle
			if h == "" {
				h = parsed.Identifier
			}
			target, err = r.store.GetAccountByHandle(h)
		}
		if err != nil {
			// Not a local account: if the handle points at another KNOTIA
			// instance, follow it over KNP.
			if parsed.Instance != "" && parsed.Instance != r.domain && r.native != nil {
				handle := parsed.Handle
				if handle == "" {
					handle = parsed.Identifier
				}
				follow, delivery, ferr := r.native.FollowRemote(ctx, account, handle, parsed.Instance)
				if ferr != nil {
					return nil, ferr
				}
				return &FollowResult{Follow: follow, Delivery: delivery}, nil
			}
			return nil, mapStoreErr(err)
		}
		if target.ID == account.ID {
			return nil, fmt.Errorf("%w: cannot follow yourself", ErrInvalidInput)
		}
		rec := model.Follow{
			ID:        model.NewID("follow"),
			Follower:  author,
			Followee:  r.mapper.AuthorFromAccount(target),
			Protocol:  model.ProtocolKnotia,
			CreatedAt: now,
		}
		stored, created := r.store.AddFollow(&rec)
		if created {
			r.store.AddNotification(&model.Notification{
				ID:        model.NewID("notif"),
				AccountID: target.ID,
				Type:      model.NotificationFollow,
				Actor:     author,
				Summary:   "followed you",
				CreatedAt: now,
			})
		}
		return &FollowResult{Follow: stored}, nil
	}

	// Remote ActivityPub account: resolve via WebFinger and send a signed Follow.
	if parsed.Protocol == model.ProtocolActivityPub && r.apub != nil {
		identifier := parsed.Identifier
		if parsed.Handle != "" {
			identifier = parsed.Handle
		}
		follow, delivery, ferr := r.apub.FollowRemote(ctx, account, identifier)
		if ferr != nil {
			return nil, ferr
		}
		return &FollowResult{Follow: follow, Delivery: delivery}, nil
	}

	protocol := parsed.Protocol
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  accountID,
		Protocol:   protocol,
		Capability: string(adapter.CapFollow),
		Target:     parsed.Identifier,
		CreatedAt:  now,
	}
	if err := r.caps.Require(ctx, protocol, adapter.CapFollow, ""); err != nil {
		d.Status = model.DeliveryRefused
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	a, ok := r.registry.Get(protocol)
	if !ok {
		d.Status = model.DeliveryRefused
		d.Reason = "no adapter registered for this protocol"
		r.store.AddDelivery(*d)
		return nil, &CapabilityError{Protocol: protocol, Capability: adapter.CapFollow, Reason: d.Reason}
	}
	profile, err := a.FetchProfile(ctx, parsed.Identifier)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	ref := adapter.ExternalRef{Protocol: protocol, Identifier: profile.ID, Instance: parsed.Instance}
	if ref.Identifier == "" {
		ref.Identifier = parsed.Identifier
	}
	res, err := a.Follow(ctx, adapter.FollowRequest{Actor: author, Target: ref})
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		r.store.AddDelivery(*d)
		return nil, err
	}
	applyDeliveryResult(d, res)
	r.store.AddDelivery(*d)

	followee := r.mapper.AuthorFromProfile(profile)
	if followee.ID == "" {
		followee.ID = ref.Identifier
	}
	if followee.Handle == "" {
		followee.Handle = parsed.Handle
		if followee.Handle == "" {
			followee.Handle = parsed.Identifier
		}
	}
	rec := model.Follow{
		ID:        model.NewID("follow"),
		Follower:  author,
		Followee:  followee,
		Protocol:  protocol,
		CreatedAt: now,
	}
	stored, _ := r.store.AddFollow(&rec)
	dCopy := *d
	return &FollowResult{Follow: stored, Delivery: &dCopy}, nil
}

// DeletePost soft-deletes a native post owned by accountID and propagates the
// deletion to remote KNOTIA instances over KNP.
func (r *Router) DeletePost(ctx context.Context, accountID, postID string) error {
	_, err := r.DeletePostWithDeliveries(ctx, accountID, postID)
	return err
}

// DeletePostWithDeliveries soft-deletes a native post, propagates deletion to
// KNP/ActivityPub plus linked external accounts (AT Protocol deleteRecord) and
// the Nostr instance bridge (NIP-09 kind 5), and returns delete delivery
// records. Browser-held identities (personal Nostr, Concrnt, Matrix) are
// deleted by the client using the crosspost records linked to the post.
func (r *Router) DeletePostWithDeliveries(ctx context.Context, accountID, postID string) ([]model.Delivery, error) {
	account, err := r.account(accountID)
	if err != nil {
		return nil, err
	}
	post, err := r.store.GetPost(postID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	linked := r.store.ListDeliveriesForPost(postID)
	if err := r.store.DeletePost(postID, accountID, r.clock()); err != nil {
		return nil, mapStoreErr(err)
	}
	results := make([]model.Delivery, 0)
	if r.native != nil {
		results = append(results, r.native.DeliverDelete(ctx, account, *post)...)
	}
	if r.apub != nil {
		results = append(results, r.apub.DeliverDelete(ctx, account, *post)...)
	}
	now := r.clock()
	// Server-side protocols (AT Protocol linked identity, external adapter
	// plugins): delete the previously published remote object through the
	// adapter. Browser-held protocols (personal Nostr, Concrnt, Matrix) are
	// handled by the client using crosspost records.
	seenDeleteTargets := make(map[string]bool)
	for _, d := range linked {
		if d.Capability != string(adapter.CapPublish) || d.RemoteObjectID == "" {
			continue
		}
		switch d.Protocol {
		case model.ProtocolKnotia, model.ProtocolActivityPub, model.ProtocolNostr:
			continue
		}
		key := string(d.Protocol) + ":" + d.RemoteObjectID
		if seenDeleteTargets[key] {
			continue
		}
		seenDeleteTargets[key] = true
		targetAdapter, ok := r.registry.Get(d.Protocol)
		if !ok {
			continue
		}
		nd := model.Delivery{
			ID: model.NewID("delivery"), AccountID: accountID, PostID: postID,
			Protocol: d.Protocol, Capability: string(adapter.CapDelete),
			Target: d.Protocol.DisplayName(), RemoteObjectID: d.RemoteObjectID, CreatedAt: now,
		}
		if capErr := r.caps.Require(ctx, d.Protocol, adapter.CapDelete, post.Visibility); capErr != nil {
			nd.Status = model.DeliveryRefused
			nd.Reason = capErr.Error()
		} else if res, derr := targetAdapter.Delete(ctx, adapter.DeleteRequest{
			Actor: post.Author,
			Target: adapter.ExternalRef{
				Protocol: d.Protocol, Identifier: d.RemoteObjectID,
			},
		}); derr != nil {
			nd.Status = model.DeliveryFailed
			nd.Reason = derr.Error()
		} else {
			applyDeliveryResult(&nd, res)
		}
		r.store.AddDelivery(nd)
		results = append(results, nd)
	}
	// Nostr instance bridge notes: publish a NIP-09 kind 5 deletion signed by
	// the bridge key. Personal-key notes are deleted by the browser signer.
	if targetAdapter, ok := r.registry.Get(model.ProtocolNostr); ok {
		if deleter, ok := targetAdapter.(BridgeNoteDeleter); ok {
			groups := make(map[string][]string)
			groupOrder := make([]string, 0)
			for _, d := range linked {
				if d.Protocol != model.ProtocolNostr || d.Capability != "crosspost" || d.RemoteObjectID == "" {
					continue
				}
				if !strings.HasPrefix(d.Target, "bridge:") {
					continue
				}
				pub := strings.TrimPrefix(d.Target, "bridge:")
				if _, exists := groups[pub]; !exists {
					groupOrder = append(groupOrder, pub)
				}
				groups[pub] = append(groups[pub], d.RemoteObjectID)
			}
			configured, currentPub, _ := deleter.BridgeInfo()
			for _, pub := range groupOrder {
				eventIDs := groups[pub]
				nd := model.Delivery{
					ID: model.NewID("delivery"), AccountID: accountID, PostID: postID,
					Protocol: model.ProtocolNostr, Capability: string(adapter.CapDelete),
					Target: "Nostr bridge", RemoteObjectID: strings.Join(eventIDs, ","), CreatedAt: now,
				}
				if !configured || !strings.EqualFold(currentPub, pub) {
					nd.Status = model.DeliveryFailed
					nd.Reason = "Nostr bridge key is not configured or has changed; cannot sign NIP-09 deletion"
				} else if delEventID, accepted, total, perr := deleter.PublishBridgeDeletion(ctx, eventIDs); perr != nil || accepted == 0 {
					nd.Status = model.DeliveryFailed
					if perr != nil {
						nd.Reason = perr.Error()
					} else {
						nd.Reason = "no relay accepted NIP-09 deletion event"
					}
				} else {
					nd.Status = model.DeliveryDelivered
					nd.Reason = "deletion event " + delEventID + " (" + strconv.Itoa(accepted) + "/" + strconv.Itoa(total) + " relays)"
				}
				r.store.AddDelivery(nd)
				results = append(results, nd)
			}
		}
	}
	return results, nil
}

func (r *Router) account(accountID string) (*model.Account, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, fmt.Errorf("%w: account_id is required", ErrInvalidInput)
	}
	a, err := r.store.GetAccount(accountID)
	if err != nil {
		return nil, mapStoreErr(err)
	}
	return a, nil
}

func applyDeliveryResult(d *model.Delivery, res *adapter.DeliveryResult) {
	if res == nil {
		d.Status = model.DeliveryFailed
		d.Reason = "adapter returned no result"
		return
	}
	d.RemoteObjectID = res.ObjectID
	if res.Note != "" {
		d.Reason = res.Note
	}
	if res.Delivered && !res.Partial {
		d.Status = model.DeliveryDelivered
	} else if res.Delivered || res.Partial {
		d.Status = model.DeliveryPartial
	} else {
		d.Status = model.DeliveryFailed
		if d.Reason == "" {
			d.Reason = "adapter reported delivery failure"
		}
	}
}

func sameAttachments(a, b []model.Attachment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mapStoreErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrConflict
	case errors.Is(err, store.ErrForbidden):
		return ErrForbidden
	default:
		return err
	}
}
