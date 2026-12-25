// Package store provides persistence for the KNOTIA core. v0.1 ships an
// in-memory implementation behind a concrete type; a PostgreSQL implementation
// with the same surface is planned for v0.2.
package store

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// Errors returned by the store.
var (
	ErrNotFound  = errors.New("store: not found")
	ErrConflict  = errors.New("store: conflict")
	ErrForbidden = errors.New("store: forbidden")
)

// Memory is a thread-safe in-memory store.
type Memory struct {
	mu                       sync.RWMutex
	accounts                 map[string]*model.Account
	identities               map[string]*model.LinkedIdentity
	identityOrder            []string
	posts                    map[string]*model.Post
	postOrder                []string
	postRevisions            map[string][]*model.PostRevision // key: post ID, oldest first
	reactions                map[string]*model.Reaction
	reactionOrder            []string
	follows                  map[string]*model.Follow
	followOrder              []string
	followChanges            []model.FollowChange
	notifications            map[string]*model.Notification
	notifOrder               []string
	deliveries               []model.Delivery
	reports                  map[string]*model.Report
	reportOrder              []string
	audit                    []model.AuditEntry
	passkeys                 map[string][]*model.Passkey // accountID -> passkeys
	media                    map[string]*model.Media
	feeds                    map[string]*model.Feed
	feedOrder                []string
	pollBallots              map[string]*model.PollBallot    // key: postID + "|" + accountID
	retryJobs                map[string]*model.DeliveryRetry // key: delivery ID
	relays                   map[string]*model.Relay
	relayOrder               []string
	timelineViews            map[string]*model.TimelineView
	timelineViewOrder        []string
	mutes                    map[string]*model.Mute
	muteOrder                []string
	blocks                   map[string]*model.Block
	blockOrder               []string
	bookmarks                map[string]*model.Bookmark
	bookmarkOrder            []string
	conversations            map[string]*model.Conversation
	conversationOrder        []string
	dmMessages               map[string][]*model.DirectMessage // key: conversation ID, oldest first
	dmReads                  map[string]*model.DMReadState     // key: conversationID|accountID
	drafts                   map[string]*model.Draft
	draftOrder               []string
	websubSubs               map[string]*model.WebSubSubscription // key: feed ID
	websubOrder              []string
	lists                    map[string]*model.UserList
	listOrder                []string
	listMembers              map[string][]*model.ListMember // key: list ID
	savedSearches            map[string]*model.SavedSearch
	savedSearchOrder         []string
	feedback                 map[string]*model.Feedback
	feedbackOrder            []string
	announcements            map[string]*model.Announcement
	announcementOrder        []string
	pendingRegistrations     map[string]*model.PendingRegistration
	pendingOrder             []string
	inviteCodes              map[string]*model.InviteCode
	inviteOrder              []string
	externalIntegrations     map[string]*model.ExternalIntegration
	externalIntegrationOrder []string
	integrationByProvider    map[string]string                // accountID|provider -> integration ID
	atprotoSessions          map[string]*model.ATProtoSession // accountID -> persisted OAuth session
	adminUserMeta            map[string]*model.AdminUserMeta  // accountID -> admin metadata
	accountEmails            map[string]*model.AccountEmail   // accountID -> private email record
	passwordResets           map[string]*model.PasswordReset  // key: hash of reset code
	pushSubs                 map[string]*model.PushSubscription
	pushSubOrder             []string
	pushPrefs                map[string]*model.PushPreference
	webPushVAPIDPublicKey    string
	webPushVAPIDPrivateKey   string
	notifHook                func(model.Notification)
	webhooks                 map[string]*model.Webhook
	webhookOrder             []string
	webhookDeliveries        []model.WebhookDelivery
	customEmojis             map[string]*model.CustomEmoji
	customEmojiOrder         []string
	totpSecrets              map[string]string
	totpRecovery             map[string][]string
	totpLastStep             map[string]int64
	totpPending              map[string]*model.TOTPSetup

	passwords    map[string]string
	sessions     map[string]*model.Session                // key: hash of session token
	knownClients map[string]map[string]*model.KnownClient // accountID -> fingerprint -> client
	tokens       map[string]*model.APIToken               // key: hash of API token
	tokenOrder   []string
	actorKeys    map[string]model.ActorKey // accountID -> ActivityPub RSA key pair

	federationMode   string // "open" or "allowlist"
	blockedInstances map[string]bool
	allowedInstances map[string]bool
	blockedEntries   map[string]model.FederationEntry
	allowedEntries   map[string]model.FederationEntry
}

// NewMemory creates an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		accounts:              make(map[string]*model.Account),
		identities:            make(map[string]*model.LinkedIdentity),
		posts:                 make(map[string]*model.Post),
		postRevisions:         make(map[string][]*model.PostRevision),
		reactions:             make(map[string]*model.Reaction),
		follows:               make(map[string]*model.Follow),
		notifications:         make(map[string]*model.Notification),
		passwords:             make(map[string]string),
		sessions:              make(map[string]*model.Session),
		knownClients:          make(map[string]map[string]*model.KnownClient),
		tokens:                make(map[string]*model.APIToken),
		actorKeys:             make(map[string]model.ActorKey),
		reports:               make(map[string]*model.Report),
		passkeys:              make(map[string][]*model.Passkey),
		media:                 make(map[string]*model.Media),
		feeds:                 make(map[string]*model.Feed),
		pollBallots:           make(map[string]*model.PollBallot),
		retryJobs:             make(map[string]*model.DeliveryRetry),
		relays:                make(map[string]*model.Relay),
		timelineViews:         make(map[string]*model.TimelineView),
		mutes:                 make(map[string]*model.Mute),
		blocks:                make(map[string]*model.Block),
		bookmarks:             make(map[string]*model.Bookmark),
		conversations:         make(map[string]*model.Conversation),
		dmMessages:            make(map[string][]*model.DirectMessage),
		dmReads:               make(map[string]*model.DMReadState),
		drafts:                make(map[string]*model.Draft),
		websubSubs:            make(map[string]*model.WebSubSubscription),
		lists:                 make(map[string]*model.UserList),
		listMembers:           make(map[string][]*model.ListMember),
		savedSearches:         make(map[string]*model.SavedSearch),
		feedback:              make(map[string]*model.Feedback),
		announcements:         make(map[string]*model.Announcement),
		pendingRegistrations:  make(map[string]*model.PendingRegistration),
		inviteCodes:           make(map[string]*model.InviteCode),
		externalIntegrations:  make(map[string]*model.ExternalIntegration),
		integrationByProvider: make(map[string]string),
		atprotoSessions:       make(map[string]*model.ATProtoSession),
		adminUserMeta:         make(map[string]*model.AdminUserMeta),
		accountEmails:         make(map[string]*model.AccountEmail),
		passwordResets:        make(map[string]*model.PasswordReset),
		pushSubs:              make(map[string]*model.PushSubscription),
		pushPrefs:             make(map[string]*model.PushPreference),
		webhooks:              make(map[string]*model.Webhook),
		customEmojis:          make(map[string]*model.CustomEmoji),
		totpSecrets:           make(map[string]string),
		totpRecovery:          make(map[string][]string),
		totpLastStep:          make(map[string]int64),
		totpPending:           make(map[string]*model.TOTPSetup),
		federationMode:        FederationModeOpen,
		blockedInstances:      make(map[string]bool),
		allowedInstances:      make(map[string]bool),
		blockedEntries:        make(map[string]model.FederationEntry),
		allowedEntries:        make(map[string]model.FederationEntry),
	}
}

// ---- Accounts ----

// CreateAccount stores a new account, rejecting duplicate usernames/handles.
func (m *Memory) CreateAccount(a *model.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.accounts {
		if strings.EqualFold(existing.Username, a.Username) || strings.EqualFold(existing.Handle, a.Handle) {
			return ErrConflict
		}
	}
	cp := *a
	cp.Links = append([]model.ProfileLink(nil), a.Links...)
	m.accounts[cp.ID] = &cp
	return nil
}

// GetAccount returns the account with the given ID.
func (m *Memory) GetAccount(id string) (*model.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.accounts[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *a
	cp.Links = append([]model.ProfileLink(nil), a.Links...)
	return &cp, nil
}

// GetAccountByHandle finds an account by handle (case-insensitive). Handles
// may be given with or without a leading '@'.
func (m *Memory) GetAccountByHandle(handle string) (*model.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	h := strings.TrimPrefix(strings.TrimSpace(handle), "@")
	for _, a := range m.accounts {
		if strings.EqualFold(strings.TrimPrefix(a.Handle, "@"), h) {
			cp := *a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// GetAccountByUsername finds an account by username (case-insensitive).
func (m *Memory) GetAccountByUsername(username string) (*model.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.accounts {
		if strings.EqualFold(a.Username, username) {
			cp := *a
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// ListAccounts returns all accounts ordered by creation time.
func (m *Memory) ListAccounts() []model.Account {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Account, 0, len(m.accounts))
	for _, a := range m.accounts {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// ---- Linked identities ----

// AddIdentity stores a linked identity. A remote identity may be linked to at
// most one KNOTIA account.
func (m *Memory) AddIdentity(li *model.LinkedIdentity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.identities {
		if existing.Protocol == li.Protocol && strings.EqualFold(existing.Identifier, li.Identifier) {
			return ErrConflict
		}
	}
	cp := *li
	m.identities[cp.ID] = &cp
	m.identityOrder = append(m.identityOrder, cp.ID)
	return nil
}

// ListIdentities returns the linked identities of an account.
func (m *Memory) ListIdentities(accountID string) []model.LinkedIdentity {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.LinkedIdentity, 0)
	for _, id := range m.identityOrder {
		li := m.identities[id]
		if li != nil && li.AccountID == accountID {
			out = append(out, *li)
		}
	}
	return out
}

// VerifyIdentity marks a linked identity as verified with the given proof.
func (m *Memory) VerifyIdentity(id string, proof model.Proof, at time.Time) (*model.LinkedIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	li, ok := m.identities[id]
	if !ok {
		return nil, ErrNotFound
	}
	li.Proof = proof
	li.Verified = true
	t := at
	li.VerifiedAt = &t
	cp := *li
	return &cp, nil
}

// ---- Posts ----

// CreatePost stores a new post.
func (m *Memory) CreatePost(p *model.Post) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.posts[p.ID]; exists {
		return ErrConflict
	}
	cp := clonePost(p)
	m.posts[cp.ID] = cp
	m.postOrder = append(m.postOrder, cp.ID)
	return nil
}

// SavePost replaces an existing post.
func (m *Memory) SavePost(p *model.Post) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.posts[p.ID]; !exists {
		return ErrNotFound
	}
	m.posts[p.ID] = clonePost(p)
	return nil
}

// GetPost returns the post with the given ID (soft-deleted posts included).
func (m *Memory) GetPost(id string) (*model.Post, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.posts[id]
	if !ok {
		return nil, ErrNotFound
	}
	return clonePost(p), nil
}

// FindPostBySourceObjectID returns a non-deleted post imported from the given
// protocol whose source object identifier matches sourceID.
func (m *Memory) FindPostBySourceObjectID(protocol model.Protocol, sourceID string) *model.Post {
	if strings.TrimSpace(sourceID) == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if p.Source.Protocol == protocol && p.Source.SourceObjectID == sourceID {
			return clonePost(p)
		}
	}
	return nil
}

// DeletePost soft-deletes a post owned by accountID.
func (m *Memory) DeletePost(id, accountID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.posts[id]
	if !ok || p.Deleted {
		return ErrNotFound
	}
	if p.Author.LocalAccountID != accountID {
		return ErrForbidden
	}
	t := at
	p.Deleted = true
	p.DeletedAt = &t
	return nil
}

// ListTimeline returns non-deleted posts newest first. An empty protocol
// returns all protocols.
func (m *Memory) ListTimeline(limit int, protocol model.Protocol) []model.Post {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Post, 0, len(m.postOrder))
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if protocol != "" && p.Source.Protocol != protocol {
			continue
		}
		out = append(out, *clonePost(p))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// ListHomeTimeline returns non-deleted posts authored by viewerID or by
// accounts followed by viewerID, newest first.
func (m *Memory) ListHomeTimeline(viewerID string, limit int, protocol model.Protocol) []model.Post {
	m.mu.RLock()
	defer m.mu.RUnlock()
	following := make(map[string]bool)
	for _, f := range m.follows {
		if f.Follower.ID == viewerID {
			following[f.Followee.ID] = true
		}
	}
	out := make([]model.Post, 0)
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if protocol != "" && p.Source.Protocol != protocol {
			continue
		}
		if p.Author.ID != viewerID && p.Author.LocalAccountID != viewerID && !following[p.Author.ID] {
			continue
		}
		out = append(out, *clonePost(p))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// ListLocalTimeline returns non-deleted posts authored by local accounts of
// this instance, newest first.
func (m *Memory) ListLocalTimeline(limit int, protocol model.Protocol) []model.Post {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Post, 0)
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if p.Source.Protocol != model.ProtocolKnotia || p.Author.LocalAccountID == "" {
			continue
		}
		if protocol != "" && p.Source.Protocol != protocol {
			continue
		}
		out = append(out, *clonePost(p))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// ListPostsByAuthor returns non-deleted posts by a canonical author ID.
func (m *Memory) ListPostsByAuthor(authorID string, limit int) []model.Post {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Post, 0)
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted || p.Author.ID != authorID {
			continue
		}
		out = append(out, *clonePost(p))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// SearchPosts performs a case-insensitive substring search over content,
// author handle/display name, and tag names.
func (m *Memory) SearchPosts(query string, limit int) []model.Post {
	q := strings.ToLower(strings.TrimSpace(query))
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Post, 0)
	if q == "" {
		return out
	}
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if postMatches(p, q) {
			out = append(out, *clonePost(p))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func postMatches(p *model.Post, q string) bool {
	if strings.Contains(strings.ToLower(p.Content), q) ||
		strings.Contains(strings.ToLower(p.Author.Handle), q) ||
		strings.Contains(strings.ToLower(p.Author.DisplayName), q) {
		return true
	}
	for _, tag := range p.Tags {
		if strings.Contains(strings.ToLower(tag.Name), q) {
			return true
		}
	}
	return false
}

// ---- Reactions ----

// AddReaction stores a reaction. One active reaction per (actor, post, kind,
// emoji) is kept; adding a duplicate returns the existing record with
// created=false.
func (m *Memory) AddReaction(r *model.Reaction) (stored *model.Reaction, created bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.reactions {
		if existing.PostID == r.PostID && existing.Actor.ID == r.Actor.ID &&
			existing.Kind == r.Kind && existing.Emoji == r.Emoji {
			cp := *existing
			return &cp, false
		}
	}
	cp := *r
	m.reactions[cp.ID] = &cp
	m.reactionOrder = append(m.reactionOrder, cp.ID)
	return &cp, true
}

// ListReactions returns reactions for a post.
func (m *Memory) ListReactions(postID string) []model.Reaction {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Reaction, 0)
	for _, id := range m.reactionOrder {
		r := m.reactions[id]
		if r != nil && r.PostID == postID {
			out = append(out, *r)
		}
	}
	return out
}

func reactionOrigin(r *model.Reaction) string {
	// Reactions performed by a local KNOTIA account belong to KNOTIA even when
	// they are delivered to a remote post's protocol.
	if r.Actor.LocalAccountID != "" {
		return string(model.ProtocolKnotia)
	}
	if r.Protocol != "" {
		return string(r.Protocol)
	}
	return string(model.ProtocolKnotia)
}

// SummarizeReactions aggregates reactions for a post, including a per-platform
// breakdown and custom emoji URLs.
func (m *Memory) SummarizeReactions(postID string) model.ReactionSummary {
	summary := model.ReactionSummary{}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, id := range m.reactionOrder {
		r := m.reactions[id]
		if r == nil || r.PostID != postID {
			continue
		}
		platform := reactionOrigin(r)
		ps := summary.ByProtocol[platform]
		switch r.Kind {
		case model.ReactionKindLike:
			summary.Likes++
			ps.Likes++
		case model.ReactionKindRepost:
			summary.Reposts++
			ps.Reposts++
		case model.ReactionKindEmoji:
			if summary.Emojis == nil {
				summary.Emojis = make(map[string]int)
			}
			summary.Emojis[r.Emoji]++
			if ps.Emojis == nil {
				ps.Emojis = make(map[string]int)
			}
			ps.Emojis[r.Emoji]++
			if r.EmojiURL != "" {
				if summary.EmojiURLs == nil {
					summary.EmojiURLs = make(map[string]string)
				}
				summary.EmojiURLs[r.Emoji] = r.EmojiURL
			}
		}
		if summary.ByProtocol == nil {
			summary.ByProtocol = make(map[string]model.ReactionProtocolSummary)
		}
		summary.ByProtocol[platform] = ps
	}
	return summary
}

func (m *Memory) removeReactionLocked(id string) *model.Reaction {
	r, ok := m.reactions[id]
	if !ok {
		return nil
	}
	cp := *r
	delete(m.reactions, id)
	for i, rid := range m.reactionOrder {
		if rid == id {
			m.reactionOrder = append(m.reactionOrder[:i], m.reactionOrder[i+1:]...)
			break
		}
	}
	return &cp
}

// RemoveReactionByID deletes a reaction by its record ID.
func (m *Memory) RemoveReactionByID(id string) *model.Reaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.removeReactionLocked(id)
}

// RemoveReactionMatching deletes the first reaction matching post/actor/kind/emoji.
func (m *Memory) RemoveReactionMatching(postID, actorID, kind, emoji string) *model.Reaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.reactionOrder {
		r := m.reactions[id]
		if r == nil {
			continue
		}
		if r.PostID == postID && r.Actor.ID == actorID && r.Kind == kind && r.Emoji == emoji {
			return m.removeReactionLocked(id)
		}
	}
	return nil
}

// RemoveReactionBySourceID deletes the reaction whose source object ID matches.
func (m *Memory) RemoveReactionBySourceID(sourceID string) *model.Reaction {
	if strings.TrimSpace(sourceID) == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.reactionOrder {
		r := m.reactions[id]
		if r == nil {
			continue
		}
		if r.SourceObjectID == sourceID {
			return m.removeReactionLocked(id)
		}
	}
	return nil
}

// RemoveReactionBySourceIDAndActor deletes a reaction by source object ID,
// requiring the actor to match (used for inbound Undo activities).
func (m *Memory) RemoveReactionBySourceIDAndActor(sourceID, actorID string) *model.Reaction {
	if strings.TrimSpace(sourceID) == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.reactionOrder {
		r := m.reactions[id]
		if r == nil {
			continue
		}
		if r.SourceObjectID == sourceID && r.Actor.ID == actorID {
			return m.removeReactionLocked(id)
		}
	}
	return nil
}

// ---- Follows ----

// AddFollow stores a follow edge, ignoring duplicates.
func (m *Memory) AddFollow(f *model.Follow) (stored *model.Follow, created bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.follows {
		if existing.Follower.ID == f.Follower.ID && existing.Followee.ID == f.Followee.ID {
			cp := *existing
			return &cp, false
		}
	}
	cp := *f
	m.follows[cp.ID] = &cp
	m.followOrder = append(m.followOrder, cp.ID)
	at := cp.CreatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	m.followChanges = append(m.followChanges, model.FollowChange{
		AccountID:  followAccountID(&cp),
		FollowerID: cp.Follower.ID,
		At:         at,
	})
	return &cp, true
}

// IsFollowing reports whether followerID follows followeeID.
func (m *Memory) IsFollowing(followerID, followeeID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, f := range m.follows {
		if f.Follower.ID == followerID && f.Followee.ID == followeeID {
			return true
		}
	}
	return false
}

// ListFollowing returns follows where actorID is the follower.
func (m *Memory) ListFollowing(actorID string) []model.Follow {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Follow, 0)
	for _, id := range m.followOrder {
		f := m.follows[id]
		if f != nil && f.Follower.ID == actorID {
			out = append(out, *f)
		}
	}
	return out
}

// ListFollowers returns follows where actorID is the followee.
func (m *Memory) ListFollowers(actorID string) []model.Follow {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Follow, 0)
	for _, id := range m.followOrder {
		f := m.follows[id]
		if f != nil && f.Followee.ID == actorID {
			out = append(out, *f)
		}
	}
	return out
}

// ---- Notifications ----

// AddNotification stores a notification and invokes the registered
// notification hook (if any) outside the store lock.
func (m *Memory) AddNotification(n *model.Notification) {
	m.mu.Lock()
	cp := *n
	m.notifications[cp.ID] = &cp
	m.notifOrder = append(m.notifOrder, cp.ID)
	hook := m.notifHook
	m.mu.Unlock()
	if hook != nil {
		hook(cp)
	}
}

// ListNotifications returns notifications for an account, newest first.
func (m *Memory) ListNotifications(accountID string) []model.Notification {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Notification, 0)
	for _, id := range m.notifOrder {
		n := m.notifications[id]
		if n != nil && n.AccountID == accountID {
			out = append(out, *n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// MarkNotificationsRead marks all notifications of an account as read.
func (m *Memory) MarkNotificationsRead(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.notifications {
		if n.AccountID == accountID {
			n.Read = true
		}
	}
}

// MarkNotificationRead marks one notification owned by accountID as read.
func (m *Memory) MarkNotificationRead(accountID, notificationID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notifications[notificationID]
	if !ok || n.AccountID != accountID {
		return ErrNotFound
	}
	n.Read = true
	return nil
}

// ---- Deliveries ----

// AddDelivery records an outbound delivery.
func (m *Memory) AddDelivery(d model.Delivery) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deliveries = append(m.deliveries, d)
}

// ListDeliveriesForPost returns delivery records linked to postID, newest first.
func (m *Memory) ListDeliveriesForPost(postID string) []model.Delivery {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Delivery, 0)
	if postID == "" {
		return out
	}
	for i := len(m.deliveries) - 1; i >= 0; i-- {
		if m.deliveries[i].PostID == postID {
			out = append(out, m.deliveries[i])
		}
	}
	return out
}

// SoftDeletePost marks a post deleted without an ownership check. It is used
// for locally mirrored copies of posts deleted on external protocols.
func (m *Memory) SoftDeletePost(id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.posts[id]
	if !ok {
		return ErrNotFound
	}
	p.Deleted = true
	t := at
	p.DeletedAt = &t
	return nil
}

// GetDelivery returns one delivery record by ID.
func (m *Memory) GetDelivery(id string) (model.Delivery, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := len(m.deliveries) - 1; i >= 0; i-- {
		if m.deliveries[i].ID == id {
			return m.deliveries[i], true
		}
	}
	return model.Delivery{}, false
}

// RemoveDelivery deletes a delivery record by ID and reports whether it existed.
func (m *Memory) RemoveDelivery(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.deliveries {
		if m.deliveries[i].ID == id {
			m.deliveries = append(m.deliveries[:i], m.deliveries[i+1:]...)
			return true
		}
	}
	return false
}

// ListDeliveries returns deliveries, newest first. An empty accountID returns
// all deliveries.
func (m *Memory) ListDeliveries(accountID string) []model.Delivery {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Delivery, 0, len(m.deliveries))
	for i := len(m.deliveries) - 1; i >= 0; i-- {
		d := m.deliveries[i]
		if accountID == "" || d.AccountID == accountID {
			out = append(out, d)
		}
	}
	return out
}

func clonePost(p *model.Post) *model.Post {
	cp := *p
	if p.Attachments != nil {
		cp.Attachments = append([]model.Attachment(nil), p.Attachments...)
	}
	if p.Tags != nil {
		cp.Tags = append([]model.Tag(nil), p.Tags...)
	}
	if p.Mentions != nil {
		cp.Mentions = append([]string(nil), p.Mentions...)
	}
	if p.EmojiURLs != nil {
		cp.EmojiURLs = make(map[string]string, len(p.EmojiURLs))
		for k, v := range p.EmojiURLs {
			cp.EmojiURLs[k] = v
		}
	}
	if p.Original != nil {
		cp.Original = append([]byte(nil), p.Original...)
	}
	if p.UpdatedAt != nil {
		t := *p.UpdatedAt
		cp.UpdatedAt = &t
	}
	if p.DeletedAt != nil {
		t := *p.DeletedAt
		cp.DeletedAt = &t
	}
	if p.QuotedSnapshot != nil {
		cp.QuotedSnapshot = clonePost(p.QuotedSnapshot)
	}
	if p.Poll != nil {
		pollCopy := *p.Poll
		pollCopy.Options = append([]model.PollOption(nil), p.Poll.Options...)
		if p.Poll.ExpiresAt != nil {
			t := *p.Poll.ExpiresAt
			pollCopy.ExpiresAt = &t
		}
		cp.Poll = &pollCopy
	}
	return &cp
}
