package store

import (
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

const maxSavedSearches = 50

// AddSavedSearch stores a saved search, rejecting duplicate queries
// (case-insensitive) for the same account.
func (m *Memory) AddSavedSearch(s *model.SavedSearch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, existing := range m.savedSearches {
		if existing == nil || existing.AccountID != s.AccountID {
			continue
		}
		count++
		if strings.EqualFold(strings.TrimSpace(existing.Query), strings.TrimSpace(s.Query)) {
			return ErrConflict
		}
	}
	if count >= maxSavedSearches {
		return ErrConflict
	}
	cp := *s
	m.savedSearches[cp.ID] = &cp
	m.savedSearchOrder = append(m.savedSearchOrder, cp.ID)
	return nil
}

// ListSavedSearches returns an account's saved searches newest first.
func (m *Memory) ListSavedSearches(accountID string) []model.SavedSearch {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.SavedSearch, 0)
	for i := len(m.savedSearchOrder) - 1; i >= 0; i-- {
		if s := m.savedSearches[m.savedSearchOrder[i]]; s != nil && s.AccountID == accountID {
			out = append(out, *s)
		}
	}
	return out
}

// DeleteSavedSearch removes a saved search owned by accountID.
func (m *Memory) DeleteSavedSearch(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.savedSearches[id]
	if !ok || s.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.savedSearches, id)
	for i, existing := range m.savedSearchOrder {
		if existing == id {
			m.savedSearchOrder = append(m.savedSearchOrder[:i], m.savedSearchOrder[i+1:]...)
			break
		}
	}
	return nil
}
