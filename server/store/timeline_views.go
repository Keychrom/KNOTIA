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

// UpdateTimelineView replaces the name and protocols of a saved view owned by
// accountID, rejecting duplicate names (case-insensitive) for that account.
func (m *Memory) UpdateTimelineView(accountID, id, name string, protocols []model.Protocol) (*model.TimelineView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.timelineViews[id]
	if !ok || v.AccountID != accountID {
		return nil, ErrNotFound
	}
	for _, existing := range m.timelineViews {
		if existing.ID != id && existing.AccountID == accountID &&
			strings.EqualFold(strings.TrimSpace(existing.Name), strings.TrimSpace(name)) {
			return nil, ErrConflict
		}
	}
	v.Name = name
	v.Protocols = append([]model.Protocol(nil), protocols...)
	cp := *v
	cp.Protocols = append([]model.Protocol(nil), v.Protocols...)
	return &cp, nil
}

// ReorderTimelineViews replaces the ordering of an account's saved views.
// ids must be a permutation of the account's existing view IDs.
func (m *Memory) ReorderTimelineViews(accountID string, ids []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	owned := make(map[string]bool)
	for _, id := range m.timelineViewOrder {
		if v := m.timelineViews[id]; v != nil && v.AccountID == accountID {
			owned[id] = true
		}
	}
	if len(ids) != len(owned) {
		return ErrNotFound
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !owned[id] || seen[id] {
			return ErrNotFound
		}
		seen[id] = true
	}
	positions := make([]int, 0, len(ids))
	for i, id := range m.timelineViewOrder {
		if owned[id] {
			positions = append(positions, i)
		}
	}
	for i, pos := range positions {
		m.timelineViewOrder[pos] = ids[i]
	}
	return nil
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
