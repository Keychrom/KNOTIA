package store

import (
	"sort"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// AddDraft stores a new draft/scheduled post.
func (m *Memory) AddDraft(d *model.Draft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.drafts[d.ID]; exists {
		return ErrConflict
	}
	cp := model.CloneDraft(d)
	m.drafts[cp.ID] = &cp
	m.draftOrder = append(m.draftOrder, cp.ID)
	return nil
}

// GetDraft returns a draft by ID.
func (m *Memory) GetDraft(id string) (*model.Draft, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.drafts[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneDraft(d)
	return &cp, nil
}

// SaveDraft replaces an existing draft.
func (m *Memory) SaveDraft(d *model.Draft) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.drafts[d.ID]; !ok {
		return ErrNotFound
	}
	cp := model.CloneDraft(d)
	m.drafts[cp.ID] = &cp
	return nil
}

// ListDrafts returns an account's drafts, most recently updated first.
func (m *Memory) ListDrafts(accountID string) []model.Draft {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Draft, 0)
	for _, id := range m.draftOrder {
		d := m.drafts[id]
		if d != nil && d.AccountID == accountID {
			out = append(out, model.CloneDraft(d))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// DeleteDraft removes a draft owned by accountID.
func (m *Memory) DeleteDraft(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.drafts[id]
	if !ok || d.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.drafts, id)
	for i, existing := range m.draftOrder {
		if existing == id {
			m.draftOrder = append(m.draftOrder[:i], m.draftOrder[i+1:]...)
			break
		}
	}
	return nil
}

// ListDueScheduled returns scheduled drafts whose ScheduledAt is at or before
// now, earliest scheduled first.
func (m *Memory) ListDueScheduled(now time.Time) []model.Draft {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Draft, 0)
	for _, id := range m.draftOrder {
		d := m.drafts[id]
		if d == nil || d.Status != model.DraftStatusScheduled || d.ScheduledAt == nil {
			continue
		}
		if !d.ScheduledAt.After(now) {
			out = append(out, model.CloneDraft(d))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ScheduledAt == nil || out[j].ScheduledAt == nil {
			return false
		}
		return out[i].ScheduledAt.Before(*out[j].ScheduledAt)
	})
	return out
}
