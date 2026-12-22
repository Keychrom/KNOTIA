package store

import (
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// AddPasskey registers a passkey for an account.
func (m *Memory) AddPasskey(p *model.Passkey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[p.AccountID]; !ok {
		return ErrNotFound
	}
	for _, existing := range m.passkeys[p.AccountID] {
		if existing.ID == p.ID {
			return ErrConflict
		}
	}
	cp := *p
	cp.Credential = append([]byte(nil), p.Credential...)
	m.passkeys[p.AccountID] = append(m.passkeys[p.AccountID], &cp)
	return nil
}

// ListPasskeys returns the passkeys registered to an account.
func (m *Memory) ListPasskeys(accountID string) []model.Passkey {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Passkey, 0, len(m.passkeys[accountID]))
	for _, p := range m.passkeys[accountID] {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// UpdatePasskeyCredential stores an updated credential blob (sign counter,
// backup state) after a successful assertion.
func (m *Memory) UpdatePasskeyCredential(accountID, id string, credential []byte, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.passkeys[accountID] {
		if p != nil && p.ID == id {
			p.Credential = append([]byte(nil), credential...)
			t := at
			p.LastUsedAt = &t
			return nil
		}
	}
	return ErrNotFound
}

// DeletePasskey removes a passkey owned by accountID.
func (m *Memory) DeletePasskey(accountID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.passkeys[accountID]
	for i, p := range list {
		if p != nil && p.ID == id {
			m.passkeys[accountID] = append(list[:i], list[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}
