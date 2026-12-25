package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/knotia-project/knotia/server/model"
)

const snapshotVersion = 1

type snapshot struct {
	Version              int                            `json:"version"`
	Accounts             []model.Account                `json:"accounts"`
	Identities           []model.LinkedIdentity         `json:"identities,omitempty"`
	Posts                []model.Post                   `json:"posts,omitempty"`
	PostRevisions        []model.PostRevision           `json:"post_revisions,omitempty"`
	Reactions            []model.Reaction               `json:"reactions,omitempty"`
	Follows              []model.Follow                 `json:"follows,omitempty"`
	Notifications        []model.Notification           `json:"notifications,omitempty"`
	Deliveries           []model.Delivery               `json:"deliveries,omitempty"`
	Reports              []model.Report                 `json:"reports,omitempty"`
	Audit                []model.AuditEntry             `json:"audit,omitempty"`
	Passkeys             []model.Passkey                `json:"passkeys,omitempty"`
	Media                []model.Media                  `json:"media,omitempty"`
	Feeds                []model.Feed                   `json:"feeds,omitempty"`
	PollBallots          []model.PollBallot             `json:"poll_ballots,omitempty"`
	RetryJobs            []model.DeliveryRetry          `json:"retry_jobs,omitempty"`
	FollowChanges        []model.FollowChange           `json:"follow_changes,omitempty"`
	Relays               []model.Relay                  `json:"relays,omitempty"`
	TimelineViews        []model.TimelineView           `json:"timeline_views,omitempty"`
	Mutes                []model.Mute                   `json:"mutes,omitempty"`
	Blocks               []model.Block                  `json:"blocks,omitempty"`
	Bookmarks            []model.Bookmark               `json:"bookmarks,omitempty"`
	Conversations        []model.Conversation           `json:"conversations,omitempty"`
	DirectMessages       []model.DirectMessage          `json:"direct_messages,omitempty"`
	DMReads              []model.DMReadState            `json:"dm_reads,omitempty"`
	Drafts               []model.Draft                  `json:"drafts,omitempty"`
	WebSubSubs           []model.WebSubSubscription     `json:"websub_subscriptions,omitempty"`
	Lists                []model.UserList               `json:"lists,omitempty"`
	ListMembers          []model.ListMember             `json:"list_members,omitempty"`
	SavedSearches        []model.SavedSearch            `json:"saved_searches,omitempty"`
	Feedback             []model.Feedback               `json:"feedback,omitempty"`
	Announcements        []model.Announcement           `json:"announcements,omitempty"`
	PendingRegistrations []model.PendingRegistration    `json:"pending_registrations,omitempty"`
	InviteCodes          []model.InviteCode             `json:"invite_codes,omitempty"`
	ExternalIntegrations []model.ExternalIntegration    `json:"external_integrations,omitempty"`
	ATProtoSessions      []model.ATProtoSession         `json:"atproto_sessions,omitempty"`
	AdminUserMeta        []model.AdminUserMeta          `json:"admin_user_meta,omitempty"`
	AccountEmails        []model.AccountEmail           `json:"account_emails,omitempty"`
	PasswordResets       map[string]model.PasswordReset `json:"password_resets,omitempty"`
	Passwords            map[string]string              `json:"passwords,omitempty"`
	Sessions             map[string]model.Session       `json:"sessions,omitempty"`
	KnownClients         map[string][]model.KnownClient `json:"known_clients,omitempty"`
	Tokens               map[string]model.APIToken      `json:"tokens,omitempty"`
	TokenOrder           []string                       `json:"token_order,omitempty"`
	ActorKeys            map[string]model.ActorKey      `json:"actor_keys,omitempty"`
	PushSubscriptions    []model.PushSubscription       `json:"push_subscriptions,omitempty"`
	PushPreferences      []model.PushPreference         `json:"push_preferences,omitempty"`
	WebPushVAPIDPublic   string                         `json:"web_push_vapid_public_key,omitempty"`
	WebPushVAPIDPrivate  string                         `json:"web_push_vapid_private_key,omitempty"`
	Webhooks             []model.Webhook                `json:"webhooks,omitempty"`
	WebhookDeliveries    []model.WebhookDelivery        `json:"webhook_deliveries,omitempty"`
	CustomEmojis         []model.CustomEmoji            `json:"custom_emojis,omitempty"`
	TOTPSecrets          map[string]string              `json:"totp_secrets,omitempty"`
	TOTPRecoveryCodes    map[string][]string            `json:"totp_recovery_codes,omitempty"`

	FederationMode   string                           `json:"federation_mode,omitempty"`
	BlockedInstances []string                         `json:"blocked_instances,omitempty"`
	AllowedInstances []string                         `json:"allowed_instances,omitempty"`
	BlockedEntries   map[string]model.FederationEntry `json:"blocked_entries,omitempty"`
	AllowedEntries   map[string]model.FederationEntry `json:"allowed_entries,omitempty"`
}

// SaveToFile writes a full snapshot of the store to path atomically (temp
// file + rename) with mode 0600. The file contains password hashes and token
// hashes; treat it as sensitive.
func (m *Memory) SaveToFile(path string) error {
	m.mu.RLock()
	snap := snapshot{Version: snapshotVersion}
	for _, a := range m.accounts {
		snap.Accounts = append(snap.Accounts, *a)
	}
	for _, id := range m.identityOrder {
		if li := m.identities[id]; li != nil {
			snap.Identities = append(snap.Identities, *li)
		}
	}
	for _, id := range m.postOrder {
		if p := m.posts[id]; p != nil {
			snap.Posts = append(snap.Posts, *p)
		}
		for _, rev := range m.postRevisions[id] {
			if rev != nil {
				snap.PostRevisions = append(snap.PostRevisions, model.ClonePostRevision(rev))
			}
		}
	}
	for _, id := range m.reactionOrder {
		if r := m.reactions[id]; r != nil {
			snap.Reactions = append(snap.Reactions, *r)
		}
	}
	for _, id := range m.followOrder {
		if f := m.follows[id]; f != nil {
			snap.Follows = append(snap.Follows, *f)
		}
	}
	for _, id := range m.notifOrder {
		if n := m.notifications[id]; n != nil {
			snap.Notifications = append(snap.Notifications, *n)
		}
	}
	snap.Deliveries = append(snap.Deliveries, m.deliveries...)
	for _, id := range m.reportOrder {
		if r := m.reports[id]; r != nil {
			snap.Reports = append(snap.Reports, *r)
		}
	}
	snap.Audit = append(snap.Audit, m.audit...)
	for _, list := range m.passkeys {
		for _, p := range list {
			if p != nil {
				snap.Passkeys = append(snap.Passkeys, *p)
			}
		}
	}
	for _, media := range m.media {
		snap.Media = append(snap.Media, *media)
	}
	for _, id := range m.feedOrder {
		if f := m.feeds[id]; f != nil {
			snap.Feeds = append(snap.Feeds, *f)
		}
	}
	for _, b := range m.pollBallots {
		if b != nil {
			cp := *b
			cp.OptionIDs = append([]string(nil), b.OptionIDs...)
			snap.PollBallots = append(snap.PollBallots, cp)
		}
	}
	for _, job := range m.retryJobs {
		if job != nil {
			cp := *job
			cp.Activity = append([]byte(nil), job.Activity...)
			snap.RetryJobs = append(snap.RetryJobs, cp)
		}
	}
	snap.FollowChanges = append([]model.FollowChange(nil), m.followChanges...)
	for _, id := range m.relayOrder {
		if r := m.relays[id]; r != nil {
			snap.Relays = append(snap.Relays, *r)
		}
	}
	for _, id := range m.timelineViewOrder {
		if v := m.timelineViews[id]; v != nil {
			cp := *v
			cp.Protocols = append([]model.Protocol(nil), v.Protocols...)
			snap.TimelineViews = append(snap.TimelineViews, cp)
		}
	}
	for _, id := range m.muteOrder {
		if v := m.mutes[id]; v != nil {
			snap.Mutes = append(snap.Mutes, *v)
		}
	}
	for _, id := range m.blockOrder {
		if v := m.blocks[id]; v != nil {
			snap.Blocks = append(snap.Blocks, *v)
		}
	}
	for _, id := range m.bookmarkOrder {
		if v := m.bookmarks[id]; v != nil {
			snap.Bookmarks = append(snap.Bookmarks, *v)
		}
	}
	for _, id := range m.conversationOrder {
		c := m.conversations[id]
		if c == nil {
			continue
		}
		snap.Conversations = append(snap.Conversations, model.CloneConversation(c))
		for _, msg := range m.dmMessages[id] {
			if msg != nil {
				snap.DirectMessages = append(snap.DirectMessages, model.CloneDirectMessage(msg))
			}
		}
	}
	for _, rs := range m.dmReads {
		if rs != nil {
			snap.DMReads = append(snap.DMReads, *rs)
		}
	}
	for _, id := range m.draftOrder {
		if d := m.drafts[id]; d != nil {
			snap.Drafts = append(snap.Drafts, model.CloneDraft(d))
		}
	}
	for _, id := range m.websubOrder {
		if sub := m.websubSubs[id]; sub != nil {
			snap.WebSubSubs = append(snap.WebSubSubs, model.CloneWebSubSubscription(sub))
		}
	}
	for _, id := range m.listOrder {
		if l := m.lists[id]; l != nil {
			snap.Lists = append(snap.Lists, *l)
		}
		for _, member := range m.listMembers[id] {
			if member != nil {
				snap.ListMembers = append(snap.ListMembers, *member)
			}
		}
	}
	for _, id := range m.savedSearchOrder {
		if s := m.savedSearches[id]; s != nil {
			snap.SavedSearches = append(snap.SavedSearches, *s)
		}
	}
	for _, id := range m.feedbackOrder {
		if f := m.feedback[id]; f != nil {
			snap.Feedback = append(snap.Feedback, *f)
		}
	}
	for _, id := range m.announcementOrder {
		if a := m.announcements[id]; a != nil {
			cp := *a
			if a.ExpiresAt != nil {
				t := *a.ExpiresAt
				cp.ExpiresAt = &t
			}
			snap.Announcements = append(snap.Announcements, cp)
		}
	}
	for _, id := range m.pendingOrder {
		if p := m.pendingRegistrations[id]; p != nil {
			cp := *p
			snap.PendingRegistrations = append(snap.PendingRegistrations, cp)
		}
	}
	for _, id := range m.inviteOrder {
		if inv := m.inviteCodes[id]; inv != nil {
			cp := *inv
			if inv.ExpiresAt != nil {
				t := *inv.ExpiresAt
				cp.ExpiresAt = &t
			}
			if inv.RevokedAt != nil {
				t := *inv.RevokedAt
				cp.RevokedAt = &t
			}
			snap.InviteCodes = append(snap.InviteCodes, cp)
		}
	}
	for _, id := range m.externalIntegrationOrder {
		if conn := m.externalIntegrations[id]; conn != nil {
			snap.ExternalIntegrations = append(snap.ExternalIntegrations, model.CloneExternalIntegration(conn))
		}
	}
	for _, sess := range m.atprotoSessions {
		if sess != nil {
			snap.ATProtoSessions = append(snap.ATProtoSessions, model.CloneATProtoSession(sess))
		}
	}
	for _, meta := range m.adminUserMeta {
		if meta != nil {
			snap.AdminUserMeta = append(snap.AdminUserMeta, *meta)
		}
	}
	for _, rec := range m.accountEmails {
		if rec != nil {
			snap.AccountEmails = append(snap.AccountEmails, *cloneAccountEmail(rec))
		}
	}
	sort.Slice(snap.AccountEmails, func(i, j int) bool { return snap.AccountEmails[i].AccountID < snap.AccountEmails[j].AccountID })
	snap.PasswordResets = make(map[string]model.PasswordReset, len(m.passwordResets))
	for k, v := range m.passwordResets {
		if v != nil {
			snap.PasswordResets[k] = *v
		}
	}
	snap.Passwords = make(map[string]string, len(m.passwords))
	for k, v := range m.passwords {
		snap.Passwords[k] = v
	}
	snap.Sessions = make(map[string]model.Session, len(m.sessions))
	for k, v := range m.sessions {
		if v != nil {
			snap.Sessions[k] = *v
		}
	}
	if len(m.knownClients) > 0 {
		snap.KnownClients = make(map[string][]model.KnownClient, len(m.knownClients))
		accountIDs := make([]string, 0, len(m.knownClients))
		for accountID := range m.knownClients {
			accountIDs = append(accountIDs, accountID)
		}
		sort.Strings(accountIDs)
		for _, accountID := range accountIDs {
			clients := m.knownClients[accountID]
			if len(clients) == 0 {
				continue
			}
			keys := make([]string, 0, len(clients))
			for key := range clients {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if client := clients[key]; client != nil {
					snap.KnownClients[accountID] = append(snap.KnownClients[accountID], *client)
				}
			}
		}
	}
	snap.Tokens = make(map[string]model.APIToken, len(m.tokens))
	for k, v := range m.tokens {
		if v != nil {
			snap.Tokens[k] = cloneAPIToken(v)
		}
	}
	snap.TokenOrder = append([]string(nil), m.tokenOrder...)
	snap.ActorKeys = make(map[string]model.ActorKey, len(m.actorKeys))
	for k, v := range m.actorKeys {
		snap.ActorKeys[k] = v
	}
	for _, id := range m.pushSubOrder {
		if sub := m.pushSubs[id]; sub != nil {
			snap.PushSubscriptions = append(snap.PushSubscriptions, clonePushSubscription(sub))
		}
	}
	prefAccounts := make([]string, 0, len(m.pushPrefs))
	for accountID := range m.pushPrefs {
		prefAccounts = append(prefAccounts, accountID)
	}
	sort.Strings(prefAccounts)
	for _, accountID := range prefAccounts {
		if pref := m.pushPrefs[accountID]; pref != nil {
			snap.PushPreferences = append(snap.PushPreferences, clonePushPreference(pref))
		}
	}
	snap.WebPushVAPIDPublic = m.webPushVAPIDPublicKey
	snap.WebPushVAPIDPrivate = m.webPushVAPIDPrivateKey
	for _, id := range m.webhookOrder {
		if w := m.webhooks[id]; w != nil {
			snap.Webhooks = append(snap.Webhooks, model.CloneWebhook(w))
		}
	}
	snap.WebhookDeliveries = append(snap.WebhookDeliveries, m.webhookDeliveries...)
	for _, key := range m.customEmojiOrder {
		if e := m.customEmojis[key]; e != nil {
			snap.CustomEmojis = append(snap.CustomEmojis, model.CloneCustomEmoji(e))
		}
	}
	if len(m.totpSecrets) > 0 {
		snap.TOTPSecrets = make(map[string]string, len(m.totpSecrets))
		for accountID, secret := range m.totpSecrets {
			if secret != "" {
				snap.TOTPSecrets[accountID] = secret
			}
		}
	}
	if len(m.totpRecovery) > 0 {
		snap.TOTPRecoveryCodes = make(map[string][]string, len(m.totpRecovery))
		for accountID, hashes := range m.totpRecovery {
			if len(hashes) > 0 {
				snap.TOTPRecoveryCodes[accountID] = append([]string(nil), hashes...)
			}
		}
	}
	snap.FederationMode = m.federationMode
	for d := range m.blockedInstances {
		snap.BlockedInstances = append(snap.BlockedInstances, d)
	}
	for d := range m.allowedInstances {
		snap.AllowedInstances = append(snap.AllowedInstances, d)
	}
	snap.BlockedEntries = make(map[string]model.FederationEntry, len(m.blockedEntries))
	for d, e := range m.blockedEntries {
		snap.BlockedEntries[d] = e
	}
	snap.AllowedEntries = make(map[string]model.FederationEntry, len(m.allowedEntries))
	for d, e := range m.allowedEntries {
		snap.AllowedEntries[d] = e
	}
	m.mu.RUnlock()

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode state: %w", err)
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("store: create state directory: %w", err)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("store: write state: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("store: replace state file: %w", err)
	}
	return nil
}

// LoadFromFile replaces the store contents with a snapshot from path. A
// missing file is not an error.
func (m *Memory) LoadFromFile(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read state %s: %w", path, err)
	}
	return m.LoadFromJSON(data)
}

// LoadFromJSON replaces the store contents with an in-memory JSON snapshot.
// Invalid JSON or an unsupported version leaves current state unchanged.
func (m *Memory) LoadFromJSON(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("store: decode state: %w", err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("store: unsupported state version %d", snap.Version)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts = make(map[string]*model.Account, len(snap.Accounts))
	for i := range snap.Accounts {
		a := snap.Accounts[i]
		m.accounts[a.ID] = &a
	}
	m.identities = make(map[string]*model.LinkedIdentity, len(snap.Identities))
	m.identityOrder = m.identityOrder[:0]
	for i := range snap.Identities {
		li := snap.Identities[i]
		m.identities[li.ID] = &li
		m.identityOrder = append(m.identityOrder, li.ID)
	}
	m.posts = make(map[string]*model.Post, len(snap.Posts))
	m.postOrder = m.postOrder[:0]
	for i := range snap.Posts {
		p := clonePost(&snap.Posts[i])
		m.posts[p.ID] = p
		m.postOrder = append(m.postOrder, p.ID)
	}
	m.postRevisions = make(map[string][]*model.PostRevision)
	for i := range snap.PostRevisions {
		rev := model.ClonePostRevision(&snap.PostRevisions[i])
		m.postRevisions[rev.PostID] = append(m.postRevisions[rev.PostID], &rev)
	}
	m.reactions = make(map[string]*model.Reaction, len(snap.Reactions))
	m.reactionOrder = m.reactionOrder[:0]
	for i := range snap.Reactions {
		r := snap.Reactions[i]
		m.reactions[r.ID] = &r
		m.reactionOrder = append(m.reactionOrder, r.ID)
	}
	m.follows = make(map[string]*model.Follow, len(snap.Follows))
	m.followOrder = m.followOrder[:0]
	for i := range snap.Follows {
		f := snap.Follows[i]
		m.follows[f.ID] = &f
		m.followOrder = append(m.followOrder, f.ID)
	}
	m.notifications = make(map[string]*model.Notification, len(snap.Notifications))
	m.notifOrder = m.notifOrder[:0]
	for i := range snap.Notifications {
		n := snap.Notifications[i]
		m.notifications[n.ID] = &n
		m.notifOrder = append(m.notifOrder, n.ID)
	}
	m.deliveries = append([]model.Delivery(nil), snap.Deliveries...)
	m.reports = make(map[string]*model.Report, len(snap.Reports))
	m.reportOrder = m.reportOrder[:0]
	for i := range snap.Reports {
		r := snap.Reports[i]
		m.reports[r.ID] = &r
		m.reportOrder = append(m.reportOrder, r.ID)
	}
	m.audit = append([]model.AuditEntry(nil), snap.Audit...)
	m.passkeys = make(map[string][]*model.Passkey)
	for i := range snap.Passkeys {
		p := snap.Passkeys[i]
		cp := p
		cp.Credential = append([]byte(nil), p.Credential...)
		m.passkeys[p.AccountID] = append(m.passkeys[p.AccountID], &cp)
	}
	m.media = make(map[string]*model.Media, len(snap.Media))
	for i := range snap.Media {
		media := snap.Media[i]
		m.media[media.ID] = &media
	}
	m.feeds = make(map[string]*model.Feed, len(snap.Feeds))
	m.feedOrder = m.feedOrder[:0]
	for i := range snap.Feeds {
		feed := snap.Feeds[i]
		m.feeds[feed.ID] = &feed
		m.feedOrder = append(m.feedOrder, feed.ID)
	}
	m.pollBallots = make(map[string]*model.PollBallot, len(snap.PollBallots))
	for i := range snap.PollBallots {
		b := snap.PollBallots[i]
		cp := b
		cp.OptionIDs = append([]string(nil), b.OptionIDs...)
		m.pollBallots[b.PostID+"|"+b.AccountID] = &cp
	}
	m.retryJobs = make(map[string]*model.DeliveryRetry, len(snap.RetryJobs))
	for i := range snap.RetryJobs {
		job := snap.RetryJobs[i]
		cp := job
		cp.Activity = append([]byte(nil), job.Activity...)
		m.retryJobs[job.DeliveryID] = &cp
	}
	m.followChanges = append(m.followChanges[:0], snap.FollowChanges...)
	m.relays = make(map[string]*model.Relay, len(snap.Relays))
	m.relayOrder = m.relayOrder[:0]
	for i := range snap.Relays {
		r := snap.Relays[i]
		m.relays[r.ID] = &r
		m.relayOrder = append(m.relayOrder, r.ID)
	}
	m.timelineViews = make(map[string]*model.TimelineView, len(snap.TimelineViews))
	m.timelineViewOrder = m.timelineViewOrder[:0]
	for i := range snap.TimelineViews {
		v := snap.TimelineViews[i]
		v.Protocols = append([]model.Protocol(nil), snap.TimelineViews[i].Protocols...)
		m.timelineViews[v.ID] = &v
		m.timelineViewOrder = append(m.timelineViewOrder, v.ID)
	}
	m.mutes = make(map[string]*model.Mute, len(snap.Mutes))
	m.muteOrder = m.muteOrder[:0]
	for i := range snap.Mutes {
		v := snap.Mutes[i]
		m.mutes[v.ID] = &v
		m.muteOrder = append(m.muteOrder, v.ID)
	}
	m.blocks = make(map[string]*model.Block, len(snap.Blocks))
	m.blockOrder = m.blockOrder[:0]
	for i := range snap.Blocks {
		v := snap.Blocks[i]
		m.blocks[v.ID] = &v
		m.blockOrder = append(m.blockOrder, v.ID)
	}
	m.bookmarks = make(map[string]*model.Bookmark, len(snap.Bookmarks))
	m.bookmarkOrder = m.bookmarkOrder[:0]
	for i := range snap.Bookmarks {
		v := snap.Bookmarks[i]
		m.bookmarks[v.ID] = &v
		m.bookmarkOrder = append(m.bookmarkOrder, v.ID)
	}
	m.conversations = make(map[string]*model.Conversation, len(snap.Conversations))
	m.conversationOrder = m.conversationOrder[:0]
	for i := range snap.Conversations {
		c := model.CloneConversation(&snap.Conversations[i])
		m.conversations[c.ID] = &c
		m.conversationOrder = append(m.conversationOrder, c.ID)
	}
	m.dmMessages = make(map[string][]*model.DirectMessage)
	for i := range snap.DirectMessages {
		msg := model.CloneDirectMessage(&snap.DirectMessages[i])
		m.dmMessages[msg.ConversationID] = append(m.dmMessages[msg.ConversationID], &msg)
	}
	m.dmReads = make(map[string]*model.DMReadState, len(snap.DMReads))
	for i := range snap.DMReads {
		rs := snap.DMReads[i]
		cp := rs
		m.dmReads[rs.ConversationID+"|"+rs.AccountID] = &cp
	}
	m.drafts = make(map[string]*model.Draft, len(snap.Drafts))
	m.draftOrder = m.draftOrder[:0]
	for i := range snap.Drafts {
		d := model.CloneDraft(&snap.Drafts[i])
		m.drafts[d.ID] = &d
		m.draftOrder = append(m.draftOrder, d.ID)
	}
	m.websubSubs = make(map[string]*model.WebSubSubscription, len(snap.WebSubSubs))
	m.websubOrder = m.websubOrder[:0]
	for i := range snap.WebSubSubs {
		sub := model.CloneWebSubSubscription(&snap.WebSubSubs[i])
		m.websubSubs[sub.FeedID] = &sub
		m.websubOrder = append(m.websubOrder, sub.FeedID)
	}
	m.lists = make(map[string]*model.UserList, len(snap.Lists))
	m.listOrder = m.listOrder[:0]
	for i := range snap.Lists {
		l := snap.Lists[i]
		m.lists[l.ID] = &l
		m.listOrder = append(m.listOrder, l.ID)
	}
	m.listMembers = make(map[string][]*model.ListMember)
	for i := range snap.ListMembers {
		member := snap.ListMembers[i]
		m.listMembers[member.ListID] = append(m.listMembers[member.ListID], &member)
	}
	m.savedSearches = make(map[string]*model.SavedSearch, len(snap.SavedSearches))
	m.savedSearchOrder = m.savedSearchOrder[:0]
	for i := range snap.SavedSearches {
		s := snap.SavedSearches[i]
		m.savedSearches[s.ID] = &s
		m.savedSearchOrder = append(m.savedSearchOrder, s.ID)
	}
	m.feedback = make(map[string]*model.Feedback, len(snap.Feedback))
	m.feedbackOrder = m.feedbackOrder[:0]
	for i := range snap.Feedback {
		f := snap.Feedback[i]
		m.feedback[f.ID] = &f
		m.feedbackOrder = append(m.feedbackOrder, f.ID)
	}
	m.announcements = make(map[string]*model.Announcement, len(snap.Announcements))
	m.announcementOrder = m.announcementOrder[:0]
	for i := range snap.Announcements {
		a := snap.Announcements[i]
		if a.ExpiresAt != nil {
			t := *a.ExpiresAt
			a.ExpiresAt = &t
		}
		m.announcements[a.ID] = &a
		m.announcementOrder = append(m.announcementOrder, a.ID)
	}

	m.pendingRegistrations = make(map[string]*model.PendingRegistration, len(snap.PendingRegistrations))
	m.pendingOrder = m.pendingOrder[:0]
	for i := range snap.PendingRegistrations {
		p := snap.PendingRegistrations[i]
		m.pendingRegistrations[p.ID] = &p
		m.pendingOrder = append(m.pendingOrder, p.ID)
	}
	m.inviteCodes = make(map[string]*model.InviteCode, len(snap.InviteCodes))
	m.inviteOrder = m.inviteOrder[:0]
	for i := range snap.InviteCodes {
		inv := snap.InviteCodes[i]
		if inv.ExpiresAt != nil {
			t := *inv.ExpiresAt
			inv.ExpiresAt = &t
		}
		if inv.RevokedAt != nil {
			t := *inv.RevokedAt
			inv.RevokedAt = &t
		}
		m.inviteCodes[inv.ID] = &inv
		m.inviteOrder = append(m.inviteOrder, inv.ID)
	}
	m.externalIntegrations = make(map[string]*model.ExternalIntegration, len(snap.ExternalIntegrations))
	m.externalIntegrationOrder = m.externalIntegrationOrder[:0]
	m.integrationByProvider = make(map[string]string, len(snap.ExternalIntegrations))
	for i := range snap.ExternalIntegrations {
		conn := model.CloneExternalIntegration(&snap.ExternalIntegrations[i])
		m.externalIntegrations[conn.ID] = &conn
		m.externalIntegrationOrder = append(m.externalIntegrationOrder, conn.ID)
		m.integrationByProvider[conn.AccountID+"|"+conn.Provider] = conn.ID
	}
	m.atprotoSessions = make(map[string]*model.ATProtoSession, len(snap.ATProtoSessions))
	for i := range snap.ATProtoSessions {
		sess := model.CloneATProtoSession(&snap.ATProtoSessions[i])
		if sess.AccountID != "" {
			m.atprotoSessions[sess.AccountID] = &sess
		}
	}
	m.adminUserMeta = make(map[string]*model.AdminUserMeta, len(snap.AdminUserMeta))
	for i := range snap.AdminUserMeta {
		meta := snap.AdminUserMeta[i]
		if meta.AccountID != "" {
			m.adminUserMeta[meta.AccountID] = &meta
		}
	}
	m.accountEmails = make(map[string]*model.AccountEmail, len(snap.AccountEmails))
	for i := range snap.AccountEmails {
		if rec := cloneAccountEmail(&snap.AccountEmails[i]); rec.AccountID != "" {
			m.accountEmails[rec.AccountID] = rec
		}
	}
	m.passwordResets = make(map[string]*model.PasswordReset, len(snap.PasswordResets))
	for k, v := range snap.PasswordResets {
		cp := v
		m.passwordResets[k] = &cp
	}
	m.passwords = make(map[string]string, len(snap.Passwords))
	for k, v := range snap.Passwords {
		m.passwords[k] = v
	}
	m.sessions = make(map[string]*model.Session, len(snap.Sessions))
	for k, v := range snap.Sessions {
		s := v
		m.sessions[k] = &s
	}
	m.knownClients = make(map[string]map[string]*model.KnownClient, len(snap.KnownClients))
	for accountID, clients := range snap.KnownClients {
		byKey := make(map[string]*model.KnownClient, len(clients))
		for i := range clients {
			c := clients[i]
			if c.Key == "" {
				c.Key = loginClientKey(c.IP, c.UserAgent)
			}
			byKey[c.Key] = &c
		}
		if len(byKey) > 0 {
			m.knownClients[accountID] = byKey
		}
	}
	m.tokens = make(map[string]*model.APIToken, len(snap.Tokens))
	for k, v := range snap.Tokens {
		t := cloneAPIToken(&v)
		m.tokens[k] = &t
	}
	m.tokenOrder = append(m.tokenOrder[:0], snap.TokenOrder...)
	m.actorKeys = make(map[string]model.ActorKey, len(snap.ActorKeys))
	for k, v := range snap.ActorKeys {
		m.actorKeys[k] = v
	}
	m.pushSubs = make(map[string]*model.PushSubscription, len(snap.PushSubscriptions))
	m.pushSubOrder = m.pushSubOrder[:0]
	for i := range snap.PushSubscriptions {
		sub := clonePushSubscription(&snap.PushSubscriptions[i])
		m.pushSubs[sub.ID] = &sub
		m.pushSubOrder = append(m.pushSubOrder, sub.ID)
	}
	m.pushPrefs = make(map[string]*model.PushPreference, len(snap.PushPreferences))
	for i := range snap.PushPreferences {
		pref := clonePushPreference(&snap.PushPreferences[i])
		if pref.AccountID != "" {
			m.pushPrefs[pref.AccountID] = &pref
		}
	}
	m.webPushVAPIDPublicKey = snap.WebPushVAPIDPublic
	m.webPushVAPIDPrivateKey = snap.WebPushVAPIDPrivate
	m.webhooks = make(map[string]*model.Webhook, len(snap.Webhooks))
	m.webhookOrder = m.webhookOrder[:0]
	for i := range snap.Webhooks {
		w := model.CloneWebhook(&snap.Webhooks[i])
		if w.ID == "" {
			continue
		}
		m.webhooks[w.ID] = &w
		m.webhookOrder = append(m.webhookOrder, w.ID)
	}
	m.webhookDeliveries = append([]model.WebhookDelivery(nil), snap.WebhookDeliveries...)
	if len(m.webhookDeliveries) > MaxWebhookDeliveries {
		m.webhookDeliveries = append([]model.WebhookDelivery(nil), m.webhookDeliveries[len(m.webhookDeliveries)-MaxWebhookDeliveries:]...)
	}
	m.customEmojis = make(map[string]*model.CustomEmoji, len(snap.CustomEmojis))
	m.customEmojiOrder = m.customEmojiOrder[:0]
	for i := range snap.CustomEmojis {
		e := model.CloneCustomEmoji(&snap.CustomEmojis[i])
		key := normalizeEmojiShortcode(e.Shortcode)
		if key == "" {
			continue
		}
		e.Shortcode = key
		m.customEmojis[key] = &e
		m.customEmojiOrder = append(m.customEmojiOrder, key)
	}
	m.totpSecrets = make(map[string]string, len(snap.TOTPSecrets))
	for accountID, secret := range snap.TOTPSecrets {
		if accountID != "" && secret != "" {
			m.totpSecrets[accountID] = secret
		}
	}
	m.totpRecovery = make(map[string][]string, len(snap.TOTPRecoveryCodes))
	for accountID, hashes := range snap.TOTPRecoveryCodes {
		if accountID != "" && len(hashes) > 0 {
			m.totpRecovery[accountID] = append([]string(nil), hashes...)
		}
	}
	m.totpLastStep = make(map[string]int64)
	m.totpPending = make(map[string]*model.TOTPSetup)
	m.federationMode = snap.FederationMode
	if m.federationMode == "" {
		m.federationMode = FederationModeOpen
	}
	m.blockedInstances = make(map[string]bool, len(snap.BlockedInstances))
	for _, d := range snap.BlockedInstances {
		m.blockedInstances[d] = true
	}
	m.allowedInstances = make(map[string]bool, len(snap.AllowedInstances))
	for _, d := range snap.AllowedInstances {
		m.allowedInstances[d] = true
	}
	m.blockedEntries = make(map[string]model.FederationEntry, len(snap.BlockedEntries))
	for d, e := range snap.BlockedEntries {
		nd := normalizeDomain(d)
		if nd == "" {
			continue
		}
		e.Domain = nd
		m.blockedEntries[nd] = e
	}
	m.allowedEntries = make(map[string]model.FederationEntry, len(snap.AllowedEntries))
	for d, e := range snap.AllowedEntries {
		nd := normalizeDomain(d)
		if nd == "" {
			continue
		}
		e.Domain = nd
		m.allowedEntries[nd] = e
	}
	return nil
}
