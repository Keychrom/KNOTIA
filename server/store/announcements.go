package store

import (
	"sort"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func cloneAnnouncement(a *model.Announcement) model.Announcement {
	cp := *a
	if a.PublishAt != nil {
		t := *a.PublishAt
		cp.PublishAt = &t
	}
	if a.ExpiresAt != nil {
		t := *a.ExpiresAt
		cp.ExpiresAt = &t
	}
	return cp
}

// AddAnnouncement stores a new instance announcement.
func (m *Memory) AddAnnouncement(a *model.Announcement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.announcements[a.ID]; exists {
		return ErrConflict
	}
	cp := cloneAnnouncement(a)
	m.announcements[cp.ID] = &cp
	m.announcementOrder = append(m.announcementOrder, cp.ID)
	return nil
}

// GetAnnouncement returns an announcement by ID.
func (m *Memory) GetAnnouncement(id string) (*model.Announcement, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.announcements[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := cloneAnnouncement(a)
	return &cp, nil
}

// SaveAnnouncement replaces an existing announcement.
func (m *Memory) SaveAnnouncement(a *model.Announcement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.announcements[a.ID]; !ok {
		return ErrNotFound
	}
	cp := cloneAnnouncement(a)
	m.announcements[cp.ID] = &cp
	return nil
}

// DeleteAnnouncement removes an announcement.
func (m *Memory) DeleteAnnouncement(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.announcements[id]; !ok {
		return ErrNotFound
	}
	delete(m.announcements, id)
	for i, existing := range m.announcementOrder {
		if existing == id {
			m.announcementOrder = append(m.announcementOrder[:i], m.announcementOrder[i+1:]...)
			break
		}
	}
	return nil
}

// ListAnnouncements returns all announcements, newest first.
func (m *Memory) ListAnnouncements() []model.Announcement {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Announcement, 0, len(m.announcementOrder))
	for i := len(m.announcementOrder) - 1; i >= 0; i-- {
		if a := m.announcements[m.announcementOrder[i]]; a != nil {
			out = append(out, cloneAnnouncement(a))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// PublishDueAnnouncements clears the pending state for any scheduled
// announcement whose publish_at has passed. Visibility is evaluated
// dynamically by Announcement.ActiveAt; this sweep only exists so callers can
// detect transitions (for example to refresh connected clients) and returns
// the announcements that became visible since the last sweep. The memory of
// already-announced IDs is kept by the caller.
func (m *Memory) PublishDueAnnouncements(now time.Time, alreadyAnnounced map[string]bool) []model.Announcement {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Announcement, 0)
	for _, id := range m.announcementOrder {
		a := m.announcements[id]
		if a == nil || a.PublishAt == nil || alreadyAnnounced[id] {
			continue
		}
		if a.Active && !now.Before(*a.PublishAt) {
			out = append(out, cloneAnnouncement(a))
		}
	}
	return out
}
