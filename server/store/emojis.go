package store

import (
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// MaxCustomEmojis caps the number of catalog entries an instance may store.
const MaxCustomEmojis = 500

func normalizeEmojiShortcode(shortcode string) string {
	return strings.ToLower(strings.TrimSpace(shortcode))
}

// CreateCustomEmoji stores a new catalog emoji, rejecting duplicate shortcodes
// and enforcing MaxCustomEmojis.
func (m *Memory) CreateCustomEmoji(e *model.CustomEmoji) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.customEmojis == nil {
		m.customEmojis = make(map[string]*model.CustomEmoji)
	}
	key := normalizeEmojiShortcode(e.Shortcode)
	if key == "" {
		return ErrForbidden
	}
	if _, exists := m.customEmojis[key]; exists {
		return ErrConflict
	}
	if len(m.customEmojis) >= MaxCustomEmojis {
		return ErrConflict
	}
	cp := model.CloneCustomEmoji(e)
	cp.Shortcode = key
	m.customEmojis[key] = &cp
	m.customEmojiOrder = append(m.customEmojiOrder, key)
	return nil
}

// GetCustomEmoji returns a catalog emoji by shortcode (case-insensitive).
func (m *Memory) GetCustomEmoji(shortcode string) (*model.CustomEmoji, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.customEmojis[normalizeEmojiShortcode(shortcode)]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneCustomEmoji(e)
	return &cp, nil
}

// ListCustomEmojis returns catalog emojis in creation order. When
// includeDisabled is false only enabled entries are returned.
func (m *Memory) ListCustomEmojis(includeDisabled bool) []model.CustomEmoji {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.CustomEmoji, 0, len(m.customEmojiOrder))
	for _, key := range m.customEmojiOrder {
		e := m.customEmojis[key]
		if e == nil {
			continue
		}
		if !includeDisabled && !e.Enabled {
			continue
		}
		out = append(out, model.CloneCustomEmoji(e))
	}
	return out
}

// UpdateCustomEmoji replaces an existing catalog emoji (shortcode is the key
// and cannot be changed).
func (m *Memory) UpdateCustomEmoji(e *model.CustomEmoji) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := normalizeEmojiShortcode(e.Shortcode)
	if _, ok := m.customEmojis[key]; !ok {
		return ErrNotFound
	}
	cp := model.CloneCustomEmoji(e)
	cp.Shortcode = key
	m.customEmojis[key] = &cp
	return nil
}

// DeleteCustomEmoji removes a catalog emoji by shortcode.
func (m *Memory) DeleteCustomEmoji(shortcode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := normalizeEmojiShortcode(shortcode)
	if _, ok := m.customEmojis[key]; !ok {
		return ErrNotFound
	}
	delete(m.customEmojis, key)
	for i, existing := range m.customEmojiOrder {
		if existing == key {
			m.customEmojiOrder = append(m.customEmojiOrder[:i], m.customEmojiOrder[i+1:]...)
			break
		}
	}
	return nil
}
