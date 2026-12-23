package store

import (
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// SaveATProtoSession stores a persisted AT Protocol OAuth session keyed by
// account ID. Tokens and the DPoP key are kept server-side only.
func (m *Memory) SaveATProtoSession(in *model.ATProtoSession) error {
	if in == nil || strings.TrimSpace(in.AccountID) == "" {
		return ErrForbidden
	}
	cp := model.CloneATProtoSession(in)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.atprotoSessions == nil {
		m.atprotoSessions = make(map[string]*model.ATProtoSession)
	}
	m.atprotoSessions[strings.TrimSpace(cp.AccountID)] = &cp
	return nil
}

// GetATProtoSession returns the persisted OAuth session for accountID.
func (m *Memory) GetATProtoSession(accountID string) (*model.ATProtoSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	sess := m.atprotoSessions[strings.TrimSpace(accountID)]
	if sess == nil {
		return nil, ErrNotFound
	}
	cp := model.CloneATProtoSession(sess)
	return &cp, nil
}

// ListATProtoSessions returns all persisted AT Protocol OAuth sessions in
// account ID order.
func (m *Memory) ListATProtoSessions() []model.ATProtoSession {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.ATProtoSession, 0, len(m.atprotoSessions))
	for _, sess := range m.atprotoSessions {
		if sess != nil {
			out = append(out, model.CloneATProtoSession(sess))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AccountID < out[j].AccountID })
	return out
}

// DeleteATProtoSession removes a persisted OAuth session.
func (m *Memory) DeleteATProtoSession(accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := strings.TrimSpace(accountID)
	if _, ok := m.atprotoSessions[key]; !ok {
		return ErrNotFound
	}
	delete(m.atprotoSessions, key)
	return nil
}
