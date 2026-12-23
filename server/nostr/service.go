// Package nostr syncs Nostr content into the KNOTIA store: contact lists
// (kind 3), followed authors' notes (kind 1), reactions (kind 7) and reposts
// (kind 6). Private keys are never handled here; writes are client-signed.
package nostr

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	nostradapter "github.com/knotia-project/knotia/adapters/nostr"
	serveradapter "github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	defaultSyncInterval = 60 * time.Second
	initialLookback     = 24 * time.Hour
	maxNotesPerSync     = 50
	maxGlobalNotes      = 50
	maxEngagementPosts  = 30
	syncTimeout         = 60 * time.Second
)

// Service periodically pulls public Nostr notes from the configured relays
// into the local store: a global stream independent of linked identities,
// plus followed authors' notes and engagement for accounts with a verified
// linked Nostr identity.
type Service struct {
	store    *store.Memory
	adapter  *nostradapter.Adapter
	mapper   *interop.ObjectMapper
	clock    func() time.Time
	logger   *slog.Logger
	interval time.Duration

	mu          sync.Mutex
	since       map[string]time.Time
	globalSince time.Time
}

// NewService creates a Nostr sync service.
func NewService(st *store.Memory, ad *nostradapter.Adapter, mapper *interop.ObjectMapper, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:    st,
		adapter:  ad,
		mapper:   mapper,
		clock:    clock,
		logger:   logger,
		interval: defaultSyncInterval,
		since:    make(map[string]time.Time),
	}
}

// SetInterval overrides the sync interval (used by tests and configuration).
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.interval = d
	}
}

// Run syncs the global public stream and all linked accounts immediately and
// then on a ticker until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.syncWithTimeout(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.syncWithTimeout(ctx)
		}
	}
}

func (s *Service) syncWithTimeout(ctx context.Context) {
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	s.SyncAll(syncCtx)
}

// SyncAll syncs the global recent public notes and every account that has a
// verified linked Nostr identity.
func (s *Service) SyncAll(ctx context.Context) {
	if n, err := s.SyncGlobal(ctx); err != nil {
		s.logger.Debug("nostr global sync failed", "err", err)
	} else if n > 0 {
		s.logger.Info("nostr global sync ingested notes", "count", n)
	}
	for _, acc := range s.store.ListAccounts() {
		if _, _, err := s.SyncAccount(ctx, acc.ID); err != nil {
			s.logger.Debug("nostr sync failed", "account", acc.ID, "err", err)
		}
	}
}

// SyncGlobal pulls recent public kind 1 notes from the configured relay pool
// without requiring any linked Nostr identity. It keeps a separate cursor so
// it works alongside per-account followed-author sync.
func (s *Service) SyncGlobal(ctx context.Context) (int, error) {
	if len(s.adapter.Relays()) == 0 {
		return 0, nil
	}
	now := s.clock()
	s.mu.Lock()
	since := s.globalSince
	s.mu.Unlock()
	if since.IsZero() {
		since = now.Add(-initialLookback)
	}
	notes, err := s.adapter.FetchRecentNotes(ctx, since, maxGlobalNotes)
	if err != nil {
		return 0, err
	}
	sort.SliceStable(notes, func(i, j int) bool { return notes[i].CreatedAt.After(notes[j].CreatedAt) })
	if len(notes) > maxGlobalNotes {
		notes = notes[:maxGlobalNotes]
	}
	ingested := s.ingestNotes(notes, now)
	s.refreshEngagement(ctx, s.localNostrAccounts(ctx))
	s.mu.Lock()
	s.globalSince = now
	s.mu.Unlock()
	return ingested, nil
}

// localNostrAccounts maps linked Nostr pubkeys (lowercase hex) to local
// account IDs so reactions made by local users are attributed to KNOTIA.
func (s *Service) localNostrAccounts(ctx context.Context) map[string]string {
	out := make(map[string]string)
	for _, acc := range s.store.ListAccounts() {
		for _, li := range s.store.ListIdentities(acc.ID) {
			if li.Protocol != model.ProtocolNostr || !li.Verified {
				continue
			}
			if hexKey, err := s.adapter.IdentityPubKeyHex(ctx, li.Identifier); err == nil && hexKey != "" {
				out[strings.ToLower(hexKey)] = acc.ID
			}
		}
	}
	return out
}

func (s *Service) refreshEngagement(ctx context.Context, localByPubkey map[string]string) int {
	reactions := 0
	for _, post := range s.store.ListTimeline(maxEngagementPosts, model.ProtocolNostr) {
		noteID := post.Source.SourceObjectID
		if noteID == "" {
			continue
		}
		if likes, err := s.adapter.FetchReactions(ctx, noteID); err == nil {
			for _, e := range likes {
				localID := localByPubkey[strings.ToLower(e.AuthorID)]
				if _, created := s.store.AddReaction(engagementReaction(post, e, false, localID)); created {
					reactions++
				}
			}
		}
		if reposts, err := s.adapter.FetchReposts(ctx, noteID); err == nil {
			for _, e := range reposts {
				localID := localByPubkey[strings.ToLower(e.AuthorID)]
				if _, created := s.store.AddReaction(engagementReaction(post, e, true, localID)); created {
					reactions++
				}
			}
		}
	}
	return reactions
}

func (s *Service) ingestNotes(notes []*serveradapter.RemotePost, now time.Time) int {
	ingested := 0
	for _, rp := range notes {
		post := s.mapper.PostFromRemote(rp)
		if _, err := s.store.GetPost(post.ID); err == nil {
			continue
		}
		if err := s.store.CreatePost(&post); err != nil {
			continue
		}
		ingested++
		if post.InReplyTo != "" {
			if parent, err := s.store.GetPost(post.InReplyTo); err == nil && parent.Author.LocalAccountID != "" {
				s.store.AddNotification(&model.Notification{
					ID: model.NewID("notif"), AccountID: parent.Author.LocalAccountID, Type: model.NotificationReply,
					PostID: post.ID, Actor: post.Author, Summary: "replied to your post", CreatedAt: now,
				})
			}
		}
	}
	return ingested
}

// SyncAccount pulls notes from the authors in the account's Nostr contact
// list and refreshes reactions/reposts for cached Nostr notes. It returns the
// number of newly ingested notes and reactions.
func (s *Service) SyncAccount(ctx context.Context, accountID string) (ingested, reactions int, err error) {
	identities := s.store.ListIdentities(accountID)
	relays := make([]string, 0, len(identities))
	for _, li := range identities {
		if li.Protocol == model.ProtocolNostr && li.Verified {
			relays = append(relays, li.Identifier)
		}
	}
	if len(relays) == 0 {
		return 0, 0, nil
	}

	now := s.clock()
	s.mu.Lock()
	since, ok := s.since[accountID]
	s.mu.Unlock()
	if !ok || since.IsZero() {
		since = now.Add(-initialLookback)
	}

	authorsSet := make(map[string]bool)
	selfByPubkey := make(map[string]string)
	for _, identifier := range relays {
		self, err := s.adapter.IdentityPubKeyHex(ctx, identifier)
		if err != nil {
			continue
		}
		selfByPubkey[strings.ToLower(self)] = accountID
		contacts, err := s.adapter.FetchContactList(ctx, self)
		if err != nil {
			continue
		}
		for _, pk := range contacts {
			if pk != "" && !strings.EqualFold(pk, self) {
				authorsSet[pk] = true
			}
		}
	}
	if len(authorsSet) == 0 {
		return 0, 0, nil
	}
	authors := make([]string, 0, len(authorsSet))
	for pk := range authorsSet {
		authors = append(authors, pk)
	}

	notes, err := s.adapter.FetchNotesByAuthors(ctx, authors, since, maxNotesPerSync)
	if err != nil {
		return 0, 0, err
	}
	ingested = s.ingestNotes(notes, now)

	reactions = s.refreshEngagement(ctx, selfByPubkey)

	s.mu.Lock()
	s.since[accountID] = now
	s.mu.Unlock()
	return ingested, reactions, nil
}

func engagementReaction(note model.Post, e nostradapter.Engagement, repost bool, localAccountID string) *model.Reaction {
	rec := model.Reaction{
		ID:     model.NewID("reaction"),
		PostID: note.ID,
		Actor: model.Author{
			Protocol: model.ProtocolNostr, ID: e.AuthorID,
			Instance: note.Source.SourceInstance, LocalAccountID: localAccountID,
		},
		Protocol:       model.ProtocolNostr,
		SourceObjectID: e.EventID,
		CreatedAt:      e.CreatedAt,
	}
	if repost {
		rec.Kind = model.ReactionKindRepost
		rec.OriginalKind = "kind6"
		return &rec
	}
	content := strings.TrimSpace(e.Content)
	if content == "" || content == "+" || content == "❤" || content == "❤️" || content == "liked" {
		rec.Kind = model.ReactionKindLike
		rec.OriginalKind = "kind7"
		return &rec
	}
	rec.Kind = model.ReactionKindEmoji
	rec.Emoji = content
	rec.EmojiURL = e.EmojiURL
	rec.OriginalKind = "kind7:" + content
	return &rec
}
