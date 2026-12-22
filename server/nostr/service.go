// Package nostr syncs Nostr content into the KNOTIA store: contact lists
// (kind 3), followed authors' notes (kind 1), reactions (kind 7) and reposts
// (kind 6). Private keys are never handled here; writes are client-signed.
package nostr

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	nostradapter "github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	defaultSyncInterval = 60 * time.Second
	initialLookback     = 24 * time.Hour
	maxNotesPerSync     = 50
	maxEngagementPosts  = 30
)

// Service periodically pulls followed Nostr authors' notes and engagement
// into the local store.
type Service struct {
	store    *store.Memory
	adapter  *nostradapter.Adapter
	mapper   *interop.ObjectMapper
	clock    func() time.Time
	logger   *slog.Logger
	interval time.Duration

	mu    sync.Mutex
	since map[string]time.Time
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

// Run syncs all accounts on a ticker until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.SyncAll(ctx)
		}
	}
}

// SyncAll syncs every account that has a verified linked Nostr identity.
func (s *Service) SyncAll(ctx context.Context) {
	for _, acc := range s.store.ListAccounts() {
		if _, _, err := s.SyncAccount(ctx, acc.ID); err != nil {
			s.logger.Debug("nostr sync failed", "account", acc.ID, "err", err)
		}
	}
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
	for _, identifier := range relays {
		self, err := s.adapter.IdentityPubKeyHex(ctx, identifier)
		if err != nil {
			continue
		}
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

	for _, post := range s.store.ListTimeline(maxEngagementPosts, model.ProtocolNostr) {
		noteID := post.Source.SourceObjectID
		if noteID == "" {
			continue
		}
		if likes, err := s.adapter.FetchReactions(ctx, noteID); err == nil {
			for _, e := range likes {
				if _, created := s.store.AddReaction(engagementReaction(post, e, false)); created {
					reactions++
				}
			}
		}
		if reposts, err := s.adapter.FetchReposts(ctx, noteID); err == nil {
			for _, e := range reposts {
				if _, created := s.store.AddReaction(engagementReaction(post, e, true)); created {
					reactions++
				}
			}
		}
	}

	s.mu.Lock()
	s.since[accountID] = now
	s.mu.Unlock()
	return ingested, reactions, nil
}

func engagementReaction(note model.Post, e nostradapter.Engagement, repost bool) *model.Reaction {
	rec := model.Reaction{
		ID:             model.NewID("reaction"),
		PostID:         note.ID,
		Actor:          model.Author{Protocol: model.ProtocolNostr, ID: e.AuthorID, Instance: note.Source.SourceInstance},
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
	rec.OriginalKind = "kind7:" + content
	return &rec
}
