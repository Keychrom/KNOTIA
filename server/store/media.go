package store

import "github.com/knotia-project/knotia/server/model"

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
