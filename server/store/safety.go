package store

import (
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

func normSafetyKey(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
}

func sameTarget(a, b *model.Mute) bool {
	if a.TargetID != "" && normSafetyKey(a.TargetID) == normSafetyKey(b.TargetID) {
		return true
	}
	if a.LocalAccountID != "" && normSafetyKey(a.LocalAccountID) == normSafetyKey(b.LocalAccountID) {
		return true
	}
	if a.Handle != "" && normSafetyKey(a.Handle) == normSafetyKey(b.Handle) {
		return true
	}
	return false
}

func sameBlockTarget(a, b *model.Block) bool {
	if a.TargetID != "" && normSafetyKey(a.TargetID) == normSafetyKey(b.TargetID) {
		return true
	}
	if a.LocalAccountID != "" && normSafetyKey(a.LocalAccountID) == normSafetyKey(b.LocalAccountID) {
		return true
	}
	if a.Handle != "" && normSafetyKey(a.Handle) == normSafetyKey(b.Handle) {
		return true
	}
	return false
}

// AddMute stores a mute preference, rejecting duplicates for the same account.
func (m *Memory) AddMute(mute *model.Mute) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.mutes {
		if existing.AccountID != mute.AccountID {
			continue
		}
		if existing.Kind != mute.Kind {
			continue
		}
		if mute.Kind == model.MuteKindKeyword {
			if strings.EqualFold(strings.TrimSpace(existing.Keyword), strings.TrimSpace(mute.Keyword)) {
				return ErrConflict
			}
			continue
		}
		if mute.Kind == model.MuteKindThread {
			if strings.TrimSpace(existing.PostID) == strings.TrimSpace(mute.PostID) {
				return ErrConflict
			}
			continue
		}
		if sameTarget(existing, mute) {
			return ErrConflict
		}
	}
	cp := *mute
	m.mutes[cp.ID] = &cp
	m.muteOrder = append(m.muteOrder, cp.ID)
	return nil
}

// ListMutes returns an account's mute preferences in creation order.
func (m *Memory) ListMutes(accountID string) []model.Mute {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Mute, 0)
	for _, id := range m.muteOrder {
		if v := m.mutes[id]; v != nil && v.AccountID == accountID {
			out = append(out, *v)
		}
	}
	return out
}

// DeleteMute removes a mute owned by accountID.
func (m *Memory) DeleteMute(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.mutes[id]
	if !ok || v.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.mutes, id)
	m.muteOrder = removeOrderID(m.muteOrder, id)
	return nil
}

// AddBlock stores a block preference, rejecting duplicates for the same account.
func (m *Memory) AddBlock(block *model.Block) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.blocks {
		if existing.AccountID == block.AccountID && sameBlockTarget(existing, block) {
			return ErrConflict
		}
	}
	cp := *block
	m.blocks[cp.ID] = &cp
	m.blockOrder = append(m.blockOrder, cp.ID)
	return nil
}

// ListBlocks returns an account's block preferences in creation order.
func (m *Memory) ListBlocks(accountID string) []model.Block {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Block, 0)
	for _, id := range m.blockOrder {
		if v := m.blocks[id]; v != nil && v.AccountID == accountID {
			out = append(out, *v)
		}
	}
	return out
}

// ListAllBlocks returns every block record across accounts (used to enforce
// blocks in both directions).
func (m *Memory) ListAllBlocks() []model.Block {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Block, 0, len(m.blockOrder))
	for _, id := range m.blockOrder {
		if v := m.blocks[id]; v != nil {
			out = append(out, *v)
		}
	}
	return out
}

// DeleteBlock removes a block owned by accountID.
func (m *Memory) DeleteBlock(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.blocks[id]
	if !ok || v.AccountID != accountID {
		return ErrNotFound
	}
	delete(m.blocks, id)
	m.blockOrder = removeOrderID(m.blockOrder, id)
	return nil
}

func removeOrderID(order []string, id string) []string {
	for i, existing := range order {
		if existing == id {
			return append(order[:i], order[i+1:]...)
		}
	}
	return order
}

// AddBookmark saves a post for accountID. It returns created=false when the
// post was already bookmarked.
func (m *Memory) AddBookmark(b *model.Bookmark) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.posts[b.PostID]; !ok {
		return false, ErrNotFound
	}
	for _, existing := range m.bookmarks {
		if existing.AccountID == b.AccountID && existing.PostID == b.PostID {
			return false, nil
		}
	}
	cp := *b
	m.bookmarks[cp.ID] = &cp
	m.bookmarkOrder = append(m.bookmarkOrder, cp.ID)
	return true, nil
}

// GetBookmark returns the bookmark for (accountID, postID), if present.
func (m *Memory) GetBookmark(accountID, postID string) (*model.Bookmark, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, b := range m.bookmarks {
		if b != nil && b.AccountID == accountID && b.PostID == postID {
			cp := *b
			return &cp, true
		}
	}
	return nil, false
}

// SetBookmarkFolder moves an existing bookmark to folder (empty means
// unfiled) and returns the updated bookmark.
func (m *Memory) SetBookmarkFolder(accountID, postID, folder string) (*model.Bookmark, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.bookmarks {
		if b != nil && b.AccountID == accountID && b.PostID == postID {
			b.Folder = folder
			cp := *b
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// RemoveBookmark deletes the bookmark for (accountID, postID), if present.
func (m *Memory) RemoveBookmark(accountID, postID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.bookmarkOrder {
		b := m.bookmarks[id]
		if b != nil && b.AccountID == accountID && b.PostID == postID {
			delete(m.bookmarks, id)
			m.bookmarkOrder = removeOrderID(m.bookmarkOrder, id)
			return nil
		}
	}
	return nil
}

// IsBookmarked reports whether accountID has bookmarked postID.
func (m *Memory) IsBookmarked(accountID, postID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if accountID == "" {
		return false
	}
	for _, b := range m.bookmarks {
		if b.AccountID == accountID && b.PostID == postID {
			return true
		}
	}
	return false
}

// ListBookmarks returns an account's bookmarks newest first.
func (m *Memory) ListBookmarks(accountID string) []model.Bookmark {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Bookmark, 0)
	for i := len(m.bookmarkOrder) - 1; i >= 0; i-- {
		if b := m.bookmarks[m.bookmarkOrder[i]]; b != nil && b.AccountID == accountID {
			out = append(out, *b)
		}
	}
	return out
}
