package store

import (
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
)

// SetPassword stores the encoded password hash for an account.
func (m *Memory) SetPassword(accountID, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return ErrNotFound
	}
	m.passwords[accountID] = hash
	return nil
}

// GetPasswordHash returns the encoded password hash for an account.
func (m *Memory) GetPasswordHash(accountID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	h, ok := m.passwords[accountID]
	if !ok {
		return "", ErrNotFound
	}
	return h, nil
}

// CreateSession creates a session for accountID and returns the plaintext
// token (only stored hashed).
func (m *Memory) CreateSession(accountID string, now time.Time, ttl time.Duration) (string, *model.Session) {
	token := auth.NewToken("ks_")
	sess := &model.Session{
		ID:        model.NewID("session"),
		AccountID: accountID,
		CreatedAt: now.UTC(),
		ExpiresAt: now.UTC().Add(ttl),
	}
	m.mu.Lock()
	m.sessions[auth.HashToken(token)] = sess
	m.mu.Unlock()
	cp := *sess
	return token, &cp
}

// GetSession returns the session for a plaintext token if it exists and has
// not expired.
func (m *Memory) GetSession(token string) (*model.Session, error) {
	hash := auth.HashToken(token)
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[hash]
	if !ok {
		return nil, ErrNotFound
	}
	if !s.ExpiresAt.After(time.Now().UTC()) {
		delete(m.sessions, hash)
		return nil, ErrNotFound
	}
	cp := *s
	return &cp, nil
}

// DeleteSession removes a session by plaintext token.
func (m *Memory) DeleteSession(token string) {
	hash := auth.HashToken(token)
	m.mu.Lock()
	delete(m.sessions, hash)
	m.mu.Unlock()
}

// CreateAPIToken creates an API token for accountID and returns the plaintext
// token (only stored hashed).
func (m *Memory) CreateAPIToken(accountID, name string, now time.Time) (string, *model.APIToken) {
	token := auth.NewToken("knotia_")
	prefix := token[:12]
	meta := &model.APIToken{
		ID:        model.NewID("token"),
		AccountID: accountID,
		Name:      name,
		Prefix:    prefix,
		CreatedAt: now.UTC(),
	}
	hash := auth.HashToken(token)
	m.mu.Lock()
	m.tokens[hash] = meta
	m.tokenOrder = append(m.tokenOrder, hash)
	m.mu.Unlock()
	cp := *meta
	return token, &cp
}

// ListAPITokens returns the API tokens of an account (metadata only).
func (m *Memory) ListAPITokens(accountID string) []model.APIToken {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.APIToken, 0)
	for _, hash := range m.tokenOrder {
		t := m.tokens[hash]
		if t != nil && t.AccountID == accountID {
			out = append(out, *t)
		}
	}
	return out
}

// FindAPIToken looks up an API token by plaintext token.
func (m *Memory) FindAPIToken(token string) (*model.APIToken, bool) {
	hash := auth.HashToken(token)
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[hash]
	if !ok {
		return nil, false
	}
	now := time.Now().UTC()
	t.LastUsedAt = &now
	cp := *t
	return &cp, true
}

// RevokeAPIToken removes an API token owned by accountID.
func (m *Memory) RevokeAPIToken(accountID, tokenID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, t := range m.tokens {
		if t.ID != tokenID {
			continue
		}
		if t.AccountID != accountID {
			return ErrForbidden
		}
		delete(m.tokens, hash)
		for i, h := range m.tokenOrder {
			if h == hash {
				m.tokenOrder = append(m.tokenOrder[:i], m.tokenOrder[i+1:]...)
				break
			}
		}
		return nil
	}
	return ErrNotFound
}
