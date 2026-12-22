// Package matrix ingests public Matrix room messages into the KNOTIA store.
package matrix

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"

	matrixadapter "github.com/knotia-project/knotia/adapters/matrix"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	defaultInterval    = 90 * time.Second
	syncTimeout        = 90 * time.Second
	maxRoomsPerServer  = 20
	maxMessagesPerRoom = 20
	maxPostsPerServer  = 50
	maxCachedPosts     = 500
)

// Service periodically reads public Matrix rooms and stores new messages.
type Service struct {
	store    *store.Memory
	adapter  *matrixadapter.Adapter
	mapper   *interop.ObjectMapper
	clock    func() time.Time
	logger   *slog.Logger
	interval time.Duration

	mu sync.RWMutex
}

// NewService creates a Matrix ingestion service.
func NewService(st *store.Memory, ad *matrixadapter.Adapter, mapper *interop.ObjectMapper, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store: st, adapter: ad, mapper: mapper, clock: clock, logger: logger,
		interval: defaultInterval,
	}
}

// SetInterval overrides the sync interval.
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.mu.Lock()
		s.interval = d
		s.mu.Unlock()
	}
}

// Servers returns the configured homeserver base URLs.
func (s *Service) Servers() []string {
	return s.adapter.BaseURLs()
}

// resolveServer validates a requested homeserver against the configured list.
// An empty value selects the first configured homeserver.
func (s *Service) resolveServer(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	servers := s.adapter.BaseURLs()
	if raw == "" {
		if len(servers) == 0 {
			return "", errors.New("matrix: no homeservers configured")
		}
		return strings.TrimRight(servers[0], "/"), nil
	}
	for _, server := range servers {
		if strings.EqualFold(strings.TrimRight(server, "/"), raw) {
			return strings.TrimRight(server, "/"), nil
		}
	}
	return "", fmt.Errorf("%w: Matrix homeserver %s is not configured", adapter.ErrInvalidInput, raw)
}

// ListPublicRooms returns public rooms for one configured homeserver, or the
// union across all configured homeservers when server is empty. The second
// return value always lists the configured homeservers.
func (s *Service) ListPublicRooms(ctx context.Context, server string) ([]matrixadapter.Room, []string, error) {
	servers := s.adapter.BaseURLs()
	if strings.TrimSpace(server) != "" {
		srv, err := s.resolveServer(server)
		if err != nil {
			return nil, servers, err
		}
		rooms, err := s.adapter.ListPublicRooms(ctx, srv)
		if err != nil {
			return nil, servers, err
		}
		return rooms, servers, nil
	}
	var rooms []matrixadapter.Room
	var lastErr error
	ok := 0
	for _, srv := range servers {
		if ctx.Err() != nil {
			return rooms, servers, ctx.Err()
		}
		batch, err := s.adapter.ListPublicRooms(ctx, srv)
		if err != nil {
			lastErr = err
			s.logger.Debug("matrix: public room listing failed", "server", srv, "err", err)
			continue
		}
		ok++
		rooms = append(rooms, batch...)
	}
	if ok == 0 && lastErr != nil {
		return nil, servers, lastErr
	}
	return rooms, servers, nil
}

// RoomTimeline reads recent messages from a room and maps them to KNOTIA
// posts. It is exposed by the public Matrix API for read-only room previews.
func (s *Service) RoomTimeline(ctx context.Context, server, roomID string, limit int) ([]model.Post, matrixadapter.Room, string, error) {
	srv, err := s.resolveServer(server)
	if err != nil {
		return nil, matrixadapter.Room{}, "", err
	}
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, matrixadapter.Room{}, srv, fmt.Errorf("%w: room_id is required", adapter.ErrInvalidInput)
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 50 {
		limit = 50
	}
	room := matrixadapter.Room{ID: roomID, Server: srv}
	if rooms, err := s.adapter.ListPublicRooms(ctx, srv); err == nil {
		for _, candidate := range rooms {
			if candidate.ID == roomID {
				room = candidate
				break
			}
		}
	}
	events, err := s.adapter.RoomMessages(ctx, srv, roomID, limit)
	if err != nil {
		return nil, room, srv, err
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].OriginServerTS < events[j].OriginServerTS })
	posts := make([]model.Post, 0, len(events))
	for _, ev := range events {
		rp, err := s.adapter.MapRoomEvent(ctx, srv, room, ev)
		if err != nil {
			continue
		}
		post := s.mapper.PostFromRemote(rp)
		posts = append(posts, post)
	}
	return posts, room, srv, nil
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
		s.logger.Debug("matrix sync failed", "err", err)
	} else if n > 0 {
		s.logger.Info("matrix sync ingested posts", "new", n)
	}
}

// SyncOnce fetches public rooms from every configured homeserver and ingests
// unseen room messages. It is safe to call repeatedly.
func (s *Service) SyncOnce(ctx context.Context) (int, error) {
	total := 0
	serversTried := 0
	var lastErr error
	for _, server := range s.adapter.BaseURLs() {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		serversTried++
		n, err := s.syncServer(ctx, server)
		total += n
		if err != nil {
			lastErr = err
			s.logger.Debug("matrix server sync failed", "server", server, "err", err)
		}
	}
	if total > 0 {
		if pruned := s.store.PruneProtocolPosts(model.ProtocolMatrix, maxCachedPosts); pruned > 0 {
			s.logger.Debug("matrix: pruned cached posts", "removed", pruned)
		}
	}
	if serversTried > 0 && lastErr != nil && total == 0 {
		return total, lastErr
	}
	return total, nil
}

func (s *Service) syncServer(ctx context.Context, server string) (int, error) {
	rooms, err := s.adapter.ListPublicRooms(ctx, server)
	if err != nil {
		return 0, err
	}
	filtered := make([]matrixadapter.Room, 0, len(rooms))
	for _, room := range rooms {
		if room.ID == "" || room.RoomType == "m.space" {
			continue
		}
		if !room.WorldReadable && !room.GuestCanJoin {
			continue
		}
		filtered = append(filtered, room)
	}
	if len(filtered) > maxRoomsPerServer {
		filtered = filtered[:maxRoomsPerServer]
	}
	ingested := 0
	for _, room := range filtered {
		if ingested >= maxPostsPerServer || ctx.Err() != nil {
			break
		}
		events, err := s.adapter.RoomMessages(ctx, server, room.ID, maxMessagesPerRoom)
		if err != nil {
			// Without an access token or guest support, message reads fail; log once per room.
			s.logger.Debug("matrix: room messages unavailable", "room", room.ID, "err", err)
			continue
		}
		sort.SliceStable(events, func(i, j int) bool { return events[i].OriginServerTS > events[j].OriginServerTS })
		for _, ev := range events {
			if ingested >= maxPostsPerServer || ctx.Err() != nil {
				break
			}
			objectID := room.ID + "/" + ev.EventID
			canonical := interop.CanonicalRemoteID(model.ProtocolMatrix, objectID)
			if _, err := s.store.GetPost(canonical); err == nil {
				continue
			}
			rp, err := s.adapter.MapRoomEvent(ctx, server, room, ev)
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
	}
	if ingested == 0 && len(filtered) > 0 {
		// Surface the first message-read error when no room was readable.
		_, err := s.adapter.RoomMessages(ctx, server, filtered[0].ID, 1)
		if err != nil && !strings.Contains(err.Error(), "guest registration") {
			return 0, err
		}
	}
	return ingested, nil
}
