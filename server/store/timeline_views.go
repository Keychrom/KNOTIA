package store

import (
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// AddTimelineView stores a saved timeline view, rejecting duplicate names
// (case-insensitive) for the same account.
func (m *Memory) AddTimelineView(v *model.TimelineView) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.timelineViews {
		if existing.AccountID == v.AccountID && strings.EqualFold(strings.TrimSpace(existing.Name), strings.TrimSpace(v.Name)) {
			return ErrConflict
		}
	}
	cp := *v
	cp.Protocols = append([]model.Protocol(nil), v.Protocols...)
	m.timelineViews[cp.ID] = &cp
	m.timelineViewOrder = append(m.timelineViewOrder, cp.ID)
	return nil
}

// ListTimelineViews returns an account's saved timeline views in creation
// order.
func (m *Memory) ListTimelineViews(accountID string) []model.TimelineView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.TimelineView, 0)
	for _, id := range m.timelineViewOrder {
		v := m.timelineViews[id]
		if v == nil || v.AccountID != accountID {
			continue
		}
		cp := *v
		cp.Protocols = append([]model.Protocol(nil), v.Protocols...)
		out = append(out, cp)
	}
	return out
}

// DeleteTimelineView removes a saved view owned by accountID.
func (m *Memory) DeleteTimelineView(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.timelineViews[id]
	if !ok || v.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.timelineViews, id)
	for i, existing := range m.timelineViewOrder {
		if existing == id {
			m.timelineViewOrder = append(m.timelineViewOrder[:i], m.timelineViewOrder[i+1:]...)
			break
		}
	}
	return nil
}
