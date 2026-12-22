package store

import (
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// AddRelay stores a relay configuration, rejecting duplicate protocol+URL
// entries (case-insensitive).
func (m *Memory) AddRelay(r *model.Relay) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.relays {
		if existing.Protocol == r.Protocol && strings.EqualFold(existing.URL, r.URL) {
			return ErrConflict
		}
	}
	cp := *r
	m.relays[cp.ID] = &cp
	m.relayOrder = append(m.relayOrder, cp.ID)
	return nil
}

// GetRelay returns a relay configuration by ID.
func (m *Memory) GetRelay(id string) (*model.Relay, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.relays[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	return &cp, nil
}

// ListRelays returns relay configurations in creation order. An empty protocol
// returns relays for all protocols.
func (m *Memory) ListRelays(protocol model.Protocol) []model.Relay {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Relay, 0, len(m.relayOrder))
	for _, id := range m.relayOrder {
		r := m.relays[id]
		if r == nil {
			continue
		}
		if protocol != "" && r.Protocol != protocol {
			continue
		}
		out = append(out, *r)
	}
	return out
}

// UpdateRelayURL replaces the URL of a relay configuration (used when an
// ActivityPub inbox URL is resolved to the canonical relay actor URL).
func (m *Memory) UpdateRelayURL(id, url string) (*model.Relay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.relays[id]
	if !ok {
		return nil, ErrNotFound
	}
	r.URL = url
	cp := *r
	return &cp, nil
}

// UpdateRelayFollow records the active ActivityPub relay Follow subscription
// and clears any previous Accept timestamp.
func (m *Memory) UpdateRelayFollow(id, followID string, sentAt time.Time) (*model.Relay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.relays[id]
	if !ok {
		return nil, ErrNotFound
	}
	t := sentAt.UTC()
	r.FollowID = followID
	r.FollowSentAt = &t
	r.AcceptedAt = nil
	cp := *r
	return &cp, nil
}

// MarkRelayAccepted records that the relay accepted the current Follow.
func (m *Memory) MarkRelayAccepted(id string, acceptedAt time.Time) (*model.Relay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.relays[id]
	if !ok {
		return nil, ErrNotFound
	}
	t := acceptedAt.UTC()
	r.AcceptedAt = &t
	cp := *r
	return &cp, nil
}

// ClearRelayFollow removes persisted Follow subscription state (used after an
// Undo so a later re-enable starts a fresh subscription).
func (m *Memory) ClearRelayFollow(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.relays[id]; ok {
		r.FollowID = ""
		r.FollowSentAt = nil
		r.AcceptedAt = nil
	}
}

// SetRelayEnabled updates the enabled flag of a relay configuration.
func (m *Memory) SetRelayEnabled(id string, enabled bool) (*model.Relay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.relays[id]
	if !ok {
		return nil, ErrNotFound
	}
	r.Enabled = enabled
	cp := *r
	return &cp, nil
}

// DeleteRelay removes a relay configuration.
func (m *Memory) DeleteRelay(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.relays[id]; !ok {
		return ErrNotFound
	}
	delete(m.relays, id)
	for i, existing := range m.relayOrder {
		if existing == id {
			m.relayOrder = append(m.relayOrder[:i], m.relayOrder[i+1:]...)
			break
		}
	}
	return nil
}
