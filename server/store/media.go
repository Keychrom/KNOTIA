package store

import (
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// AddMedia stores media metadata, rejecting duplicate IDs.
func (m *Memory) AddMedia(media *model.Media) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if media == nil || media.ID == "" {
		return ErrConflict
	}
	if _, exists := m.media[media.ID]; exists {
		return ErrConflict
	}
	cp := *media
	m.media[cp.ID] = &cp
	return nil
}

// GetMedia returns media metadata by ID.
func (m *Memory) GetMedia(id string) (*model.Media, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	media, ok := m.media[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *media
	return &cp, nil
}

// ListMedia returns media uploaded by accountID, newest first.
func (m *Memory) ListMedia(accountID string) []model.Media {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Media, 0)
	for _, media := range m.media {
		if media != nil && media.AccountID == accountID {
			out = append(out, *media)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// DeleteMedia removes media metadata when it belongs to accountID.
func (m *Memory) DeleteMedia(id, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	media, ok := m.media[id]
	if !ok {
		return ErrNotFound
	}
	if media.AccountID != accountID {
		return ErrForbidden
	}
	delete(m.media, id)
	return nil
}

// DeleteMediaAsAdmin removes media metadata without an ownership check.
func (m *Memory) DeleteMediaAsAdmin(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.media[id]; !ok {
		return ErrNotFound
	}
	delete(m.media, id)
	return nil
}

// ListAllMedia returns every uploaded media record, newest first.
func (m *Memory) ListAllMedia() []model.Media {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Media, 0, len(m.media))
	for _, media := range m.media {
		if media != nil {
			out = append(out, *media)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ReferencedMediaIDs collects local media IDs referenced by account profiles
// (avatar/header), posts (attachments, quote snapshots, revision history),
// drafts and direct messages.
func (m *Memory) ReferencedMediaIDs() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make(map[string]bool)
	addURL := func(raw string) {
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, "/media/") {
			return
		}
		id := strings.TrimPrefix(raw, "/media/")
		if idx := strings.IndexAny(id, "?#"); idx >= 0 {
			id = id[:idx]
		}
		if id != "" {
			ids[id] = true
		}
	}
	addAtt := func(list []model.Attachment) {
		for _, att := range list {
			addURL(att.URL)
		}
	}
	for _, a := range m.accounts {
		if a != nil {
			addURL(a.AvatarURL)
			addURL(a.HeaderURL)
		}
	}
	var walkPost func(p *model.Post)
	walkPost = func(p *model.Post) {
		if p == nil {
			return
		}
		addAtt(p.Attachments)
		for _, rev := range m.postRevisions[p.ID] {
			if rev != nil {
				addAtt(rev.Attachments)
			}
		}
		if p.QuotedSnapshot != nil {
			walkPost(p.QuotedSnapshot)
		}
	}
	for _, p := range m.posts {
		walkPost(p)
	}
	for _, d := range m.drafts {
		if d != nil {
			addAtt(d.Attachments)
		}
	}
	for _, list := range m.dmMessages {
		for _, msg := range list {
			if msg != nil {
				addAtt(msg.Attachments)
			}
		}
	}
	return ids
}

// UpdateAccountProfile updates editable profile fields and refreshes the
// author snapshot on the account's existing posts.
func (m *Memory) UpdateAccountProfile(accountID, displayName, bio, avatarURL string) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	account.DisplayName = displayName
	account.Bio = bio
	account.AvatarURL = avatarURL
	for _, p := range m.posts {
		if p.Author.LocalAccountID == accountID {
			p.Author.DisplayName = displayName
			p.Author.AvatarURL = avatarURL
		}
	}
	cp := *account
	return &cp, nil
}

// UpdateAccountHeader sets or clears the account's profile header image URL.
func (m *Memory) UpdateAccountHeader(accountID, headerURL string) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	account.HeaderURL = headerURL
	cp := *account
	return &cp, nil
}

// UpdateAccountLinks replaces the account's profile links (already validated
// by the API layer) and returns an isolated copy.
func (m *Memory) UpdateAccountLinks(accountID string, links []model.ProfileLink) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	account.Links = append([]model.ProfileLink(nil), links...)
	cp := *account
	cp.Links = append([]model.ProfileLink(nil), account.Links...)
	return &cp, nil
}

// SetAccountPinnedPost sets or clears the account's pinned post ID.
func (m *Memory) SetAccountPinnedPost(accountID, postID string) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	account.PinnedPostID = postID
	cp := *account
	return &cp, nil
}
