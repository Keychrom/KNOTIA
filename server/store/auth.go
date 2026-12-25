package store

import (
	"sort"
	"strings"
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
	return m.CreateSessionWithMeta(accountID, now, ttl, model.SessionMeta{})
}

// CreateSessionWithMeta creates a session recording client metadata (user
// agent and IP) for device management.
func (m *Memory) CreateSessionWithMeta(accountID string, now time.Time, ttl time.Duration, meta model.SessionMeta) (string, *model.Session) {
	token := auth.NewToken("ks_")
	ua := strings.TrimSpace(meta.UserAgent)
	if len(ua) > 300 {
		ua = ua[:300]
	}
	ip := strings.TrimSpace(meta.IP)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	sess := &model.Session{
		ID:        model.NewID("session"),
		AccountID: accountID,
		UserAgent: ua,
		IP:        ip,
		NewDevice: meta.NewDevice,
		Trusted:   meta.Trusted,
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
// not expired, updating LastUsedAt (throttled to once per 30 seconds).
func (m *Memory) GetSession(token string) (*model.Session, error) {
	hash := auth.HashToken(token)
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[hash]
	if !ok {
		return nil, ErrNotFound
	}
	now := time.Now().UTC()
	if !s.ExpiresAt.After(now) {
		delete(m.sessions, hash)
		return nil, ErrNotFound
	}
	if s.LastUsedAt == nil || now.Sub(*s.LastUsedAt) >= 30*time.Second {
		t := now
		s.LastUsedAt = &t
	}
	cp := *s
	if s.LastUsedAt != nil {
		t := *s.LastUsedAt
		cp.LastUsedAt = &t
	}
	return &cp, nil
}

// ListSessions returns active sessions for accountID, newest first.
func (m *Memory) ListSessions(accountID string) []model.Session {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Session, 0)
	for hash, s := range m.sessions {
		if s == nil {
			continue
		}
		if !s.ExpiresAt.After(now) {
			delete(m.sessions, hash)
			continue
		}
		if s.AccountID != accountID {
			continue
		}
		cp := *s
		if s.LastUsedAt != nil {
			t := *s.LastUsedAt
			cp.LastUsedAt = &t
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// SetSessionTrusted marks a session's device as trusted or untrusted. Trust
// is applied to every active session of the account sharing the same IP and
// User-Agent, and to the remembered known-client entry so future logins from
// that device inherit the trust state.
func (m *Memory) SetSessionTrusted(accountID, sessionID string, trusted bool) (*model.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var target *model.Session
	for _, s := range m.sessions {
		if s == nil || s.ID != sessionID {
			continue
		}
		if s.AccountID != accountID {
			return nil, ErrForbidden
		}
		target = s
		break
	}
	if target == nil {
		return nil, ErrNotFound
	}
	for _, s := range m.sessions {
		if s == nil || s.AccountID != accountID {
			continue
		}
		if s == target || (s.IP == target.IP && s.UserAgent == target.UserAgent) {
			s.Trusted = trusted
		}
	}
	key := loginClientKey(target.IP, target.UserAgent)
	if m.knownClients == nil {
		m.knownClients = make(map[string]map[string]*model.KnownClient)
	}
	clients := m.knownClients[accountID]
	if clients == nil {
		clients = make(map[string]*model.KnownClient)
		m.knownClients[accountID] = clients
	}
	if kc, ok := clients[key]; ok && kc != nil {
		kc.Trusted = trusted
	} else {
		clients[key] = &model.KnownClient{
			AccountID:   accountID,
			Key:         key,
			IP:          target.IP,
			UserAgent:   target.UserAgent,
			Trusted:     trusted,
			FirstSeenAt: target.CreatedAt,
			LastSeenAt:  target.CreatedAt,
			LoginCount:  1,
		}
	}
	cp := *target
	return &cp, nil
}

// RevokeSessionByID removes a session owned by accountID.
func (m *Memory) RevokeSessionByID(accountID, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, s := range m.sessions {
		if s == nil || s.ID != sessionID {
			continue
		}
		if s.AccountID != accountID {
			return ErrForbidden
		}
		delete(m.sessions, hash)
		return nil
	}
	return ErrNotFound
}

// RevokeOtherSessions deletes every session of accountID except keepSessionID
// and returns the number removed.
func (m *Memory) RevokeOtherSessions(accountID, keepSessionID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := 0
	for hash, s := range m.sessions {
		if s == nil || s.AccountID != accountID || s.ID == keepSessionID {
			continue
		}
		delete(m.sessions, hash)
		removed++
	}
	return removed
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
	return m.CreateAPITokenWithOptions(accountID, name, now, nil, nil)
}

// CreateAPITokenWithOptions creates a scoped and optionally expiring API
// token. Empty scopes keep legacy full access.
func (m *Memory) CreateAPITokenWithOptions(accountID, name string, now time.Time, scopes []string, expiresAt *time.Time) (string, *model.APIToken) {
	return m.CreateAPITokenWithPolicy(accountID, name, now, scopes, expiresAt, nil)
}

// CreateAPITokenWithPolicy creates an API token with optional scopes, expiry
// and an IP/CIDR allowlist. Empty allowedIPs leaves the token unrestricted.
func (m *Memory) CreateAPITokenWithPolicy(accountID, name string, now time.Time, scopes []string, expiresAt *time.Time, allowedIPs []string) (string, *model.APIToken) {
	token := auth.NewToken("knotia_")
	prefix := token[:12]
	meta := &model.APIToken{
		ID:         model.NewID("token"),
		AccountID:  accountID,
		Name:       name,
		Prefix:     prefix,
		Scopes:     append([]string(nil), scopes...),
		AllowedIPs: append([]string(nil), allowedIPs...),
		CreatedAt:  now.UTC(),
	}
	if expiresAt != nil {
		t := expiresAt.UTC()
		meta.ExpiresAt = &t
	}
	hash := auth.HashToken(token)
	m.mu.Lock()
	m.tokens[hash] = meta
	m.tokenOrder = append(m.tokenOrder, hash)
	m.mu.Unlock()
	cp := cloneAPIToken(meta)
	return token, &cp
}

func cloneAPIToken(t *model.APIToken) model.APIToken {
	cp := *t
	cp.Scopes = append([]string(nil), t.Scopes...)
	cp.AllowedIPs = append([]string(nil), t.AllowedIPs...)
	if t.ExpiresAt != nil {
		e := *t.ExpiresAt
		cp.ExpiresAt = &e
	}
	if t.LastUsedAt != nil {
		l := *t.LastUsedAt
		cp.LastUsedAt = &l
	}
	return cp
}

// ListAPITokens returns the API tokens of an account (metadata only).
func (m *Memory) ListAPITokens(accountID string) []model.APIToken {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.APIToken, 0)
	for _, hash := range m.tokenOrder {
		t := m.tokens[hash]
		if t != nil && t.AccountID == accountID {
			out = append(out, cloneAPIToken(t))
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
	if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
		delete(m.tokens, hash)
		for i, h := range m.tokenOrder {
			if h == hash {
				m.tokenOrder = append(m.tokenOrder[:i], m.tokenOrder[i+1:]...)
				break
			}
		}
		return nil, false
	}
	t.LastUsedAt = &now
	cp := cloneAPIToken(t)
	return &cp, true
}

// GetAPIToken returns metadata for one token owned by accountID. Expired
// tokens are pruned and reported as not found.
func (m *Memory) GetAPIToken(accountID, tokenID string) (*model.APIToken, error) {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, t := range m.tokens {
		if t == nil || t.ID != tokenID {
			continue
		}
		if t.AccountID != accountID {
			return nil, ErrForbidden
		}
		if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			delete(m.tokens, hash)
			for i, h := range m.tokenOrder {
				if h == hash {
					m.tokenOrder = append(m.tokenOrder[:i], m.tokenOrder[i+1:]...)
					break
				}
			}
			return nil, ErrNotFound
		}
		cp := cloneAPIToken(t)
		return &cp, nil
	}
	return nil, ErrNotFound
}

// UpdateAPIToken updates the editable metadata of an API token owned by
// accountID while keeping its ID, prefix, creation time and last-used time.
// Expired tokens are pruned and reported as not found.
func (m *Memory) UpdateAPIToken(accountID, tokenID, name string, scopes []string, allowedIPs []string, expiresAt *time.Time) (*model.APIToken, error) {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	for hash, t := range m.tokens {
		if t == nil || t.ID != tokenID {
			continue
		}
		if t.AccountID != accountID {
			return nil, ErrForbidden
		}
		if t.ExpiresAt != nil && !t.ExpiresAt.After(now) {
			delete(m.tokens, hash)
			for i, h := range m.tokenOrder {
				if h == hash {
					m.tokenOrder = append(m.tokenOrder[:i], m.tokenOrder[i+1:]...)
					break
				}
			}
			return nil, ErrNotFound
		}
		t.Name = name
		t.Scopes = append([]string(nil), scopes...)
		t.AllowedIPs = append([]string(nil), allowedIPs...)
		if expiresAt != nil {
			e := expiresAt.UTC()
			t.ExpiresAt = &e
		} else {
			t.ExpiresAt = nil
		}
		cp := cloneAPIToken(t)
		return &cp, nil
	}
	return nil, ErrNotFound
}

// RotateAPIToken replaces an API token owned by accountID with a fresh token
// that keeps the same name, scopes and absolute expiry. The old token stops
// working immediately. Expired tokens are removed and reported as not found.
func (m *Memory) RotateAPIToken(accountID, tokenID string, now time.Time) (string, *model.APIToken, error) {
	now = now.UTC()
	token := auth.NewToken("knotia_")
	prefix := token[:12]
	hash := auth.HashToken(token)
	m.mu.Lock()
	defer m.mu.Unlock()
	var oldHash string
	var old *model.APIToken
	for h, t := range m.tokens {
		if t != nil && t.ID == tokenID {
			if t.AccountID != accountID {
				return "", nil, ErrForbidden
			}
			oldHash = h
			old = t
			break
		}
	}
	if old == nil {
		return "", nil, ErrNotFound
	}
	removeFromOrder := func(h string) {
		for i, existing := range m.tokenOrder {
			if existing == h {
				m.tokenOrder = append(m.tokenOrder[:i], m.tokenOrder[i+1:]...)
				return
			}
		}
	}
	if old.ExpiresAt != nil && !old.ExpiresAt.After(now) {
		delete(m.tokens, oldHash)
		removeFromOrder(oldHash)
		return "", nil, ErrNotFound
	}
	meta := &model.APIToken{
		ID:         model.NewID("token"),
		AccountID:  accountID,
		Name:       old.Name,
		Prefix:     prefix,
		Scopes:     append([]string(nil), old.Scopes...),
		AllowedIPs: append([]string(nil), old.AllowedIPs...),
		CreatedAt:  now,
	}
	if old.ExpiresAt != nil {
		t := old.ExpiresAt.UTC()
		meta.ExpiresAt = &t
	}
	delete(m.tokens, oldHash)
	replaced := false
	for i, existing := range m.tokenOrder {
		if existing == oldHash {
			m.tokenOrder[i] = hash
			replaced = true
			break
		}
	}
	if !replaced {
		m.tokenOrder = append(m.tokenOrder, hash)
	}
	m.tokens[hash] = meta
	cp := cloneAPIToken(meta)
	return token, &cp, nil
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
