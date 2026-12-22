package store

import "github.com/knotia-project/knotia/server/model"

// SaveWebSubSubscription stores or replaces the WebSub subscription for a feed.
func (m *Memory) SaveWebSubSubscription(sub *model.WebSubSubscription) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := model.CloneWebSubSubscription(sub)
	m.websubSubs[cp.FeedID] = &cp
	if !m.websubOrderHas(cp.FeedID) {
		m.websubOrder = append(m.websubOrder, cp.FeedID)
	}
	return nil
}

func (m *Memory) websubOrderHas(feedID string) bool {
	for _, id := range m.websubOrder {
		if id == feedID {
			return true
		}
	}
	return false
}

// GetWebSubSubscription returns the subscription for a feed, if any.
func (m *Memory) GetWebSubSubscription(feedID string) *model.WebSubSubscription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sub, ok := m.websubSubs[feedID]
	if !ok {
		return nil
	}
	cp := model.CloneWebSubSubscription(sub)
	return &cp
}

// FindWebSubSubscriptionByToken finds a subscription by its callback token.
func (m *Memory) FindWebSubSubscriptionByToken(token string) *model.WebSubSubscription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if token == "" {
		return nil
	}
	for _, sub := range m.websubSubs {
		if sub != nil && sub.CallbackToken == token {
			cp := model.CloneWebSubSubscription(sub)
			return &cp
		}
	}
	return nil
}

// DeleteWebSubSubscription removes the subscription for a feed.
func (m *Memory) DeleteWebSubSubscription(feedID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.websubSubs, feedID)
	for i, id := range m.websubOrder {
		if id == feedID {
			m.websubOrder = append(m.websubOrder[:i], m.websubOrder[i+1:]...)
			break
		}
	}
}

// ListWebSubSubscriptions returns all subscriptions (order unspecified).
func (m *Memory) ListWebSubSubscriptions() []model.WebSubSubscription {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.WebSubSubscription, 0, len(m.websubSubs))
	for _, sub := range m.websubSubs {
		if sub != nil {
			out = append(out, model.CloneWebSubSubscription(sub))
		}
	}
	return out
}
