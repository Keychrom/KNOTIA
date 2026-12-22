package store

import (
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// AddFeed stores a new feed subscription, rejecting duplicate URLs for the
// same account.
func (m *Memory) AddFeed(f *model.Feed) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.feeds {
		if existing.AccountID == f.AccountID && strings.EqualFold(existing.URL, f.URL) {
			return ErrConflict
		}
	}
	cp := *f
	m.feeds[cp.ID] = &cp
	m.feedOrder = append(m.feedOrder, cp.ID)
	return nil
}

// GetFeed returns a feed subscription by ID.
func (m *Memory) GetFeed(id string) (*model.Feed, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.feeds[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *f
	return &cp, nil
}

// ListFeeds returns all feed subscriptions in creation order.
func (m *Memory) ListFeeds() []model.Feed {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Feed, 0, len(m.feedOrder))
	for _, id := range m.feedOrder {
		if f := m.feeds[id]; f != nil {
			out = append(out, *f)
		}
	}
	return out
}

// SaveFeed replaces an existing feed subscription.
func (m *Memory) SaveFeed(f *model.Feed) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.feeds[f.ID]; !ok {
		return ErrNotFound
	}
	cp := *f
	m.feeds[cp.ID] = &cp
	return nil
}

// DeleteFeed removes a feed subscription.
func (m *Memory) DeleteFeed(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.feeds[id]; !ok {
		return ErrNotFound
	}
	delete(m.feeds, id)
	for i, existing := range m.feedOrder {
		if existing == id {
			m.feedOrder = append(m.feedOrder[:i], m.feedOrder[i+1:]...)
			break
		}
	}
	return nil
}

// FindPostBySource returns a non-deleted post with the given protocol and
// source object ID, used for feed de-duplication.
func (m *Memory) FindPostBySource(protocol model.Protocol, sourceObjectID string) (*model.Post, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.posts {
		if p != nil && !p.Deleted && p.Source.Protocol == protocol && p.Source.SourceObjectID == sourceObjectID {
			return clonePost(p), nil
		}
	}
	return nil, ErrNotFound
}

// ListFeedPosts returns non-deleted posts imported from RSS/Atom feeds,
// newest first.
func (m *Memory) ListFeedPosts(limit int) []model.Post {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Post, 0)
	for _, id := range m.postOrder {
		p := m.posts[id]
		if p == nil || p.Deleted {
			continue
		}
		if p.Source.Protocol != model.ProtocolRSS && p.Source.Protocol != model.ProtocolAtom {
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
