// Package concrnt periodically ingests public Concrnt community timeline
// posts into the KNOTIA store using the read-only Concrnt adapter.
package concrnt

import (
	"context"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	concrntadapter "github.com/knotia-project/knotia/adapters/concrnt"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	defaultInterval          = 60 * time.Second
	syncTimeout              = 90 * time.Second
	maxPostsPerServer        = 50
	maxCommunityURIsPerQuery = 25
	maxRecentPerBatch        = 24
	maxCachedPosts           = 500
	maxReactionPosts         = 20
)

// Service polls enabled Concrnt servers for public community timelines.
type Service struct {
	store    *store.Memory
	adapter  *concrntadapter.Adapter
	mapper   *interop.ObjectMapper
	clock    func() time.Time
	logger   *slog.Logger
	interval time.Duration

	mu      sync.RWMutex
	servers []string
}

// NewService creates a Concrnt ingestion service.
func NewService(st *store.Memory, ad *concrntadapter.Adapter, mapper *interop.ObjectMapper, clock func() time.Time, logger *slog.Logger) *Service {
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
		interval: defaultInterval,
		servers:  []string{concrntadapter.DefaultServerURL},
	}
}

// SetInterval overrides the sync interval (tests and configuration).
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.mu.Lock()
		s.interval = d
		s.mu.Unlock()
	}
}

// SetServers replaces the configured Concrnt server base URLs. An empty list
// restores the default public server.
func (s *Service) SetServers(servers []string) {
	seen := make(map[string]bool)
	out := make([]string, 0, len(servers))
	for _, raw := range servers {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" || seen[u] {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) == 0 {
		out = []string{concrntadapter.DefaultServerURL}
	}
	s.mu.Lock()
	s.servers = out
	s.mu.Unlock()
}

// Servers returns a copy of the configured Concrnt server URLs.
func (s *Service) Servers() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.servers...)
}

// IngestCommitted maps a client-signed Concrnt commit into the local timeline
// immediately after the Concrnt server accepts it. Duplicate commits are
// idempotent and return the existing post.
func (s *Service) IngestCommitted(ctx context.Context, signedDocument []byte) (*model.Post, error) {
	rp, err := s.adapter.CommittedPost(ctx, signedDocument)
	if err != nil {
		return nil, err
	}
	post := s.mapper.PostFromRemote(rp)
	if existing, err := s.store.GetPost(post.ID); err == nil {
		return existing, nil
	}
	if err := s.store.CreatePost(&post); err != nil {
		if existing, getErr := s.store.GetPost(post.ID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	if post.InReplyTo != "" {
		if parent, err := s.store.GetPost(post.InReplyTo); err == nil && parent.Author.LocalAccountID != "" {
			s.store.AddNotification(&model.Notification{
				ID: model.NewID("notif"), AccountID: parent.Author.LocalAccountID, Type: model.NotificationReply,
				PostID: post.ID, Actor: post.Author, Summary: "replied to your post", CreatedAt: s.clock(),
			})
		}
	}
	return &post, nil
}

// RemoveCommitted marks the locally mirrored Concrnt post deleted after a
// client-signed delete document was accepted by the Concrnt server.
func (s *Service) RemoveCommitted(ctx context.Context, signedDocument []byte) (*model.Post, error) {
	target, err := s.adapter.CommittedDeletionTarget(signedDocument)
	if err != nil {
		return nil, err
	}
	canonical := interop.CanonicalRemoteID(model.ProtocolConcrnt, target)
	post, err := s.store.GetPost(canonical)
	if err != nil {
		return nil, nil
	}
	if err := s.store.SoftDeletePost(canonical, s.clock()); err != nil {
		return nil, err
	}
	return post, nil
}

// Run syncs immediately and then on a ticker until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.syncWithTimeout(ctx)
	for {
		s.mu.RLock()
		interval := s.interval
		s.mu.RUnlock()
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.syncWithTimeout(ctx)
		}
	}
}

func (s *Service) syncWithTimeout(ctx context.Context) {
	syncCtx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if n, err := s.SyncOnce(syncCtx); err != nil {
		s.logger.Debug("concrnt sync failed", "err", err)
	} else if n > 0 {
		s.logger.Info("concrnt sync ingested posts", "new", n)
	}
}

// SyncOnce fetches public community timelines from every configured server
// and ingests new posts. It is safe to call repeatedly.
func (s *Service) SyncOnce(ctx context.Context) (int, error) {
	total := 0
	serversTried := 0
	var lastErr error
	for _, server := range s.Servers() {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		serversTried++
		n, err := s.syncServer(ctx, server)
		total += n
		if err != nil {
			lastErr = err
			s.logger.Debug("concrnt server sync failed", "server", server, "err", err)
		}
	}
	if total > 0 {
		if pruned := s.store.PruneProtocolPosts(model.ProtocolConcrnt, maxCachedPosts); pruned > 0 {
			s.logger.Debug("concrnt: pruned cached posts", "removed", pruned)
		}
	}
	s.refreshReactions(ctx)
	if serversTried > 0 && lastErr != nil && total == 0 {
		return total, lastErr
	}
	return total, nil
}

// refreshReactions fetches Concrnt like and emoji reaction associations for
// recent cached Concrnt posts and reconciles the local reaction records.
func (s *Service) refreshReactions(ctx context.Context) {
	for _, post := range s.store.ListTimeline(maxReactionPosts, model.ProtocolConcrnt) {
		if ctx.Err() != nil {
			return
		}
		uri := strings.TrimSpace(post.Source.SourceObjectID)
		if !strings.HasPrefix(strings.ToLower(uri), "cckv://") {
			continue
		}
		associations, err := s.adapter.FetchAssociations(ctx, uri)
		if err != nil {
			continue
		}
		seen := make(map[string]bool)
		for _, assoc := range associations {
			if assoc.Target != "" && assoc.Target != uri {
				continue
			}
			kind := ""
			emoji := ""
			emojiURL := ""
			switch {
			case strings.HasSuffix(assoc.Schema, "/a/like.json"):
				kind = model.ReactionKindLike
			case strings.HasSuffix(assoc.Schema, "/a/reaction.json"):
				kind = model.ReactionKindEmoji
				emoji = strings.TrimSpace(assoc.Shortcode)
				if emoji == "" {
					continue
				}
				lowerURL := strings.ToLower(strings.TrimSpace(assoc.ImageURL))
				if strings.HasPrefix(lowerURL, "http://") || strings.HasPrefix(lowerURL, "https://") {
					emojiURL = strings.TrimSpace(assoc.ImageURL)
				}
			default:
				continue
			}
			if assoc.CCFS != "" {
				seen[assoc.CCFS] = true
			}
			author := model.Author{
				Protocol:    model.ProtocolConcrnt,
				ID:          assoc.Author,
				Handle:      assoc.Handle,
				DisplayName: assoc.DisplayName,
				AvatarURL:   assoc.AvatarURL,
				Instance:    assoc.Instance,
			}
			if author.Handle == "" {
				author.Handle = "@" + assoc.Author
			}
			if author.DisplayName == "" {
				author.DisplayName = assoc.Author
			}
			createdAt := assoc.CreatedAt
			if createdAt.IsZero() {
				createdAt = s.clock()
			}
			originalKind := kind
			if emoji != "" {
				originalKind = kind + ":" + emoji
			}
			rec := model.Reaction{
				ID:             model.NewID("reaction"),
				PostID:         post.ID,
				Actor:          author,
				Kind:           kind,
				Emoji:          emoji,
				EmojiURL:       emojiURL,
				OriginalKind:   originalKind,
				Protocol:       model.ProtocolConcrnt,
				SourceObjectID: assoc.CCFS,
				CreatedAt:      createdAt,
			}
			s.store.AddReaction(&rec)
		}
		// Remove cached remote associations that no longer exist on Concrnt.
		for _, existing := range s.store.ListReactions(post.ID) {
			if existing.Protocol != model.ProtocolConcrnt || existing.SourceObjectID == "" {
				continue
			}
			if !seen[existing.SourceObjectID] {
				s.store.RemoveReactionByID(existing.ID)
			}
		}
	}
}

func (s *Service) syncServer(ctx context.Context, server string) (int, error) {
	communities, err := s.adapter.ListCommunities(ctx, server)
	if err != nil {
		return 0, err
	}
	// Query recent entries for the discovered communities (newest + oldest
	// pages include long-standing communities such as Arrival Lounge) in
	// bounded URI batches, then merge by timestamp.
	uris := make([]string, 0, len(communities))
	seenURIs := make(map[string]bool)
	for _, community := range communities {
		if community.URI == "" || seenURIs[community.URI] {
			continue
		}
		seenURIs[community.URI] = true
		uris = append(uris, community.URI)
	}
	entries := make([]concrntadapter.TimelineEntry, 0)
	for start := 0; start < len(uris); start += maxCommunityURIsPerQuery {
		end := start + maxCommunityURIsPerQuery
		if end > len(uris) {
			end = len(uris)
		}
		batch, err := s.adapter.TimelineRecent(ctx, server, uris[start:end], maxRecentPerBatch)
		if err != nil {
			continue
		}
		entries = append(entries, batch...)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Timestamp.After(entries[j].Timestamp) })
	ingested := 0
	seenHrefs := make(map[string]bool)
	for _, entry := range entries {
		if ingested >= maxPostsPerServer || ctx.Err() != nil {
			break
		}
		href := strings.TrimSpace(entry.Href)
		if href == "" || seenHrefs[href] {
			continue
		}
		seenHrefs[href] = true
		canonical := interop.CanonicalRemoteID(model.ProtocolConcrnt, href)
		if _, err := s.store.GetPost(canonical); err == nil {
			continue
		}
		rp, err := s.adapter.FetchPost(ctx, href)
		if err != nil {
			continue
		}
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
					PostID: post.ID, Actor: post.Author, Summary: "replied to your post", CreatedAt: s.clock(),
				})
			}
		}
	}
	return ingested, nil
}
