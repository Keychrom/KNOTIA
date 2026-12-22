// Package atproto ingests public AT Protocol posts from a Jetstream relay into
// the KNOTIA store. It requires no linked identity or PDS session: posts are
// read from the public firehose and mapped as remote AT Protocol objects.
package atproto

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	atprotodapter "github.com/knotia-project/knotia/adapters/atproto"
	serveradapter "github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	// DefaultJetstreamEndpoint is the public Bluesky Jetstream endpoint used
	// when no ws:// or wss:// AT Protocol relay is configured.
	DefaultJetstreamEndpoint = "wss://jetstream2.us-east.bsky.network/subscribe"

	defaultSyncInterval  = 30 * time.Second
	defaultConnectWindow = 15 * time.Second
	defaultMaxPerCycle   = 40
	// maxCachedATProtoPosts bounds the local cache of remote AT Protocol posts
	// so a continuous firehose cannot grow the state snapshot without limit.
	maxCachedATProtoPosts = 500
	profileCacheTTL       = 10 * time.Minute
	jetstreamCollection   = "app.bsky.feed.post"
)

type profileCacheEntry struct {
	profile adapterProfile
	at      time.Time
}

// adapterProfile is an alias kept local to avoid copying maps in tests.
type adapterProfile = serveradapter.RemoteProfile

// Service subscribes to AT Protocol Jetstream relays and ingests public post
// records into the store.
type Service struct {
	store    *store.Memory
	adapter  *atprotodapter.Adapter
	mapper   *interop.ObjectMapper
	clock    func() time.Time
	logger   *slog.Logger
	interval time.Duration
	window   time.Duration
	maxPosts int

	mu              sync.RWMutex
	endpoints       []string
	defaultEndpoint string

	profileMu sync.Mutex
	profiles  map[string]profileCacheEntry
}

// NewService creates an AT Protocol Jetstream ingestion service.
func NewService(st *store.Memory, ad *atprotodapter.Adapter, mapper *interop.ObjectMapper, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:           st,
		adapter:         ad,
		mapper:          mapper,
		clock:           clock,
		logger:          logger,
		interval:        defaultSyncInterval,
		window:          defaultConnectWindow,
		maxPosts:        defaultMaxPerCycle,
		endpoints:       []string{DefaultJetstreamEndpoint},
		defaultEndpoint: DefaultJetstreamEndpoint,
		profiles:        make(map[string]profileCacheEntry),
	}
}

// SetInterval overrides the pause between ingestion windows.
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.mu.Lock()
		s.interval = d
		s.mu.Unlock()
	}
}

// SetWindow overrides how long a single Jetstream connection reads messages.
func (s *Service) SetWindow(d time.Duration) {
	if d > 0 {
		s.mu.Lock()
		s.window = d
		s.mu.Unlock()
	}
}

// SetMaxPostsPerCycle bounds how many post records are processed per connection.
func (s *Service) SetMaxPostsPerCycle(n int) {
	if n > 0 {
		s.mu.Lock()
		s.maxPosts = n
		s.mu.Unlock()
	}
}

// SetDefaultEndpoint overrides the endpoint used when no ws:// or wss://
// relay is configured (for example via KNOTIA_ATPROTO_JETSTREAM).
func (s *Service) SetDefaultEndpoint(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	s.mu.Lock()
	s.defaultEndpoint = raw
	if len(s.endpoints) == 0 {
		s.endpoints = []string{raw}
	}
	s.mu.Unlock()
}

// SetEndpoints replaces the configured Jetstream endpoints. A nil slice
// restores the default public Jetstream endpoint; an explicit empty slice
// disables ingestion (all configured ws/wss relays were disabled).
func (s *Service) SetEndpoints(urls []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if urls == nil {
		s.endpoints = []string{s.defaultEndpoint}
		return
	}
	seen := make(map[string]bool, len(urls))
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] || !isWebSocketURL(raw) {
			continue
		}
		seen[raw] = true
		out = append(out, raw)
	}
	s.endpoints = out
}

// Endpoints returns a copy of the active Jetstream endpoints.
func (s *Service) Endpoints() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.endpoints...)
}

func isWebSocketURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "ws" || u.Scheme == "wss"
}

// Run continuously ingests AT Protocol posts until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if len(s.Endpoints()) == 0 {
			s.logger.Debug("atproto: jetstream ingestion disabled (no enabled ws/wss relay)")
		} else if ingested, updated, err := s.SyncOnce(ctx); err != nil {
			if ctx.Err() == nil {
				s.logger.Debug("atproto: jetstream sync failed", "err", err)
			}
		} else if ingested > 0 || updated > 0 {
			s.logger.Info("atproto: jetstream ingested posts", "new", ingested, "updated", updated)
		}
		s.mu.RLock()
		interval := s.interval
		s.mu.RUnlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// SyncOnce connects to one configured Jetstream endpoint, reads a bounded
// batch of post records, and ingests them. It returns the number of newly
// created and updated posts.
func (s *Service) SyncOnce(ctx context.Context) (ingested, updated int, err error) {
	endpoints := s.Endpoints()
	if len(endpoints) == 0 {
		return 0, 0, nil
	}
	var lastErr error
	for _, endpoint := range endpoints {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		newCount, updatedCount, err := s.syncEndpoint(ctx, endpoint)
		if err == nil {
			if pruned := s.store.PruneProtocolPosts(model.ProtocolATProto, maxCachedATProtoPosts); pruned > 0 {
				s.logger.Debug("atproto: pruned cached posts", "removed", pruned)
			}
			return newCount, updatedCount, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("atproto: no Jetstream endpoint available")
	}
	return 0, 0, lastErr
}

func withJetstreamQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	if q.Get("wantedCollections") == "" {
		q.Set("wantedCollections", jetstreamCollection)
	}
	if q.Get("format") == "" {
		q.Set("format", "json")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Service) syncEndpoint(ctx context.Context, endpoint string) (ingested, updated int, err error) {
	dialCtx, cancelDial := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dialCtx, withJetstreamQuery(endpoint), nil)
	cancelDial()
	if err != nil {
		return 0, 0, fmt.Errorf("atproto: jetstream dial %s: %w", endpoint, err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(2 << 20)

	s.mu.RLock()
	window := s.window
	maxPosts := s.maxPosts
	s.mu.RUnlock()
	windowCtx, cancelWindow := context.WithTimeout(ctx, window)
	defer cancelWindow()

	handled := 0
	for {
		if windowCtx.Err() != nil {
			if ctx.Err() != nil {
				return ingested, updated, ctx.Err()
			}
			return ingested, updated, nil
		}
		_, data, err := conn.Read(windowCtx)
		if err != nil {
			if ctx.Err() != nil {
				return ingested, updated, ctx.Err()
			}
			// A closed connection or expired read window ends this batch; the
			// next cycle reconnects.
			return ingested, updated, nil
		}
		newCount, updatedCount, ok := s.processMessage(ctx, data)
		ingested += newCount
		updated += updatedCount
		if ok {
			handled++
			if handled >= maxPosts {
				return ingested, updated, nil
			}
		}
	}
}

type jetstreamEvent struct {
	Did    string           `json:"did"`
	TimeUS int64            `json:"time_us"`
	Kind   string           `json:"kind"`
	Commit *jetstreamCommit `json:"commit"`
}

type jetstreamCommit struct {
	Rev        string          `json:"rev"`
	Operation  string          `json:"operation"`
	Collection string          `json:"collection"`
	RKey       string          `json:"rkey"`
	Record     json.RawMessage `json:"record"`
	CID        string          `json:"cid"`
}

type bskyPostRecord struct {
	Type      string          `json:"$type"`
	Text      string          `json:"text"`
	CreatedAt string          `json:"createdAt"`
	Reply     *bskyReply      `json:"reply"`
	Facets    []bskyFacet     `json:"facets"`
	Embed     json.RawMessage `json:"embed"`
}

type bskyReply struct {
	Parent struct {
		URI string `json:"uri"`
	} `json:"parent"`
}

type bskyFacet struct {
	Features []struct {
		Type string `json:"$type"`
		Tag  string `json:"tag"`
		DID  string `json:"did"`
	} `json:"features"`
}

func (s *Service) processMessage(ctx context.Context, raw []byte) (ingested, updated int, handled bool) {
	var ev jetstreamEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return 0, 0, false
	}
	if ev.Kind != "commit" || ev.Commit == nil {
		return 0, 0, false
	}
	c := ev.Commit
	if strings.ToLower(c.Collection) != jetstreamCollection {
		return 0, 0, false
	}
	if c.Operation != "create" && c.Operation != "update" {
		return 0, 0, false
	}
	if ev.Did == "" || c.RKey == "" {
		return 0, 0, false
	}
	var rec bskyPostRecord
	if err := json.Unmarshal(c.Record, &rec); err != nil {
		return 0, 0, false
	}
	if rec.Type != "" && rec.Type != jetstreamCollection {
		return 0, 0, false
	}
	if strings.TrimSpace(rec.Text) == "" {
		return 0, 0, false
	}

	uri := "at://" + ev.Did + "/" + jetstreamCollection + "/" + c.RKey
	createdAt := s.clock()
	if rec.CreatedAt != "" {
		if t, err := time.Parse(time.RFC3339Nano, rec.CreatedAt); err == nil {
			createdAt = t
		}
	} else if ev.TimeUS > 0 {
		createdAt = time.UnixMicro(ev.TimeUS).UTC()
	}
	profile := s.authorProfile(ctx, ev.Did)

	var tags []model.Tag
	var mentions []string
	for _, facet := range rec.Facets {
		for _, feat := range facet.Features {
			switch feat.Type {
			case "app.bsky.richtext.facet#tag":
				if feat.Tag != "" {
					tags = append(tags, model.Tag{Type: "hashtag", Name: "#" + feat.Tag})
				}
			case "app.bsky.richtext.facet#mention":
				if feat.DID != "" {
					mentions = append(mentions, feat.DID)
				}
			}
		}
	}
	inReplyTo := ""
	if rec.Reply != nil {
		inReplyTo = rec.Reply.Parent.URI
	}
	quoted := quotedPostURI(rec.Embed)

	rp := &serveradapter.RemotePost{
		Protocol:           model.ProtocolATProto,
		ObjectID:           uri,
		Author:             profile,
		Content:            rec.Text,
		Visibility:         model.VisibilityPublic,
		CreatedAt:          createdAt,
		InReplyTo:          inReplyTo,
		QuotedPostID:       quoted,
		Tags:               tags,
		Mentions:           mentions,
		SignatureReference: c.CID,
		Raw:                append([]byte(nil), raw...),
	}
	post := s.mapper.PostFromRemote(rp)
	now := s.clock()

	if existing, err := s.store.GetPost(post.ID); err == nil {
		// A duplicate create is still a handled message; an update refreshes
		// the cached remote post in place.
		if c.Operation == "update" && !existing.Deleted {
			existing.Content = post.Content
			existing.Tags = post.Tags
			existing.Mentions = post.Mentions
			existing.InReplyTo = post.InReplyTo
			existing.QuotedPostID = post.QuotedPostID
			existing.Original = post.Original
			updatedAt := now
			existing.UpdatedAt = &updatedAt
			if err := s.store.SavePost(existing); err != nil {
				return 0, 0, false
			}
			return 0, 1, true
		}
		return 0, 0, true
	}
	if err := s.store.CreatePost(&post); err != nil {
		return 0, 0, false
	}
	if post.InReplyTo != "" {
		if parent, err := s.store.GetPost(post.InReplyTo); err == nil && parent.Author.LocalAccountID != "" {
			s.store.AddNotification(&model.Notification{
				ID: model.NewID("notif"), AccountID: parent.Author.LocalAccountID, Type: model.NotificationReply,
				PostID: post.ID, Actor: post.Author, Summary: "replied to your post", CreatedAt: now,
			})
		}
	}
	return 1, 0, true
}

func quotedPostURI(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var embed struct {
		Record *struct {
			URI    string `json:"uri"`
			Record *struct {
				URI string `json:"uri"`
			} `json:"record"`
		} `json:"record"`
	}
	if json.Unmarshal(raw, &embed) != nil || embed.Record == nil {
		return ""
	}
	if embed.Record.URI != "" {
		return embed.Record.URI
	}
	if embed.Record.Record != nil {
		return embed.Record.Record.URI
	}
	return ""
}

func (s *Service) authorProfile(ctx context.Context, did string) serveradapter.RemoteProfile {
	now := s.clock()
	s.profileMu.Lock()
	if cached, ok := s.profiles[did]; ok && now.Sub(cached.at) < profileCacheTTL {
		profile := cached.profile
		s.profileMu.Unlock()
		return profile
	}
	s.profileMu.Unlock()
	profile, err := s.adapter.FetchProfile(ctx, did)
	if err != nil || profile == nil || profile.ID == "" {
		return serveradapter.RemoteProfile{
			Protocol: model.ProtocolATProto, ID: did, Handle: did, Instance: "bsky.app",
		}
	}
	p := *profile
	if p.Protocol == "" {
		p.Protocol = model.ProtocolATProto
	}
	if p.Instance == "" {
		p.Instance = "bsky.app"
	}
	s.profileMu.Lock()
	s.profiles[did] = profileCacheEntry{profile: p, at: now}
	s.profileMu.Unlock()
	return p
}
