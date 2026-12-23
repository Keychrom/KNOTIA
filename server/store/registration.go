package store

import (
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// CreatePendingRegistration stores a registration request waiting for admin
// approval. Duplicate usernames and handles are rejected across accounts and
// other pending registrations.
func (m *Memory) CreatePendingRegistration(p *model.PendingRegistration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if strings.EqualFold(a.Username, p.Username) || strings.EqualFold(a.Handle, p.Handle) {
			return ErrConflict
		}
	}
	for _, existing := range m.pendingRegistrations {
		if strings.EqualFold(existing.Username, p.Username) || strings.EqualFold(existing.Handle, p.Handle) {
			return ErrConflict
		}
	}
	cp := *p
	m.pendingRegistrations[cp.ID] = &cp
	m.pendingOrder = append(m.pendingOrder, cp.ID)
	return nil
}

// GetPendingRegistration returns one pending registration by ID.
func (m *Memory) GetPendingRegistration(id string) (*model.PendingRegistration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.pendingRegistrations[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *p
	return &cp, nil
}

// GetPendingRegistrationByUsername finds a pending registration by username.
func (m *Memory) GetPendingRegistrationByUsername(username string) (*model.PendingRegistration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.pendingRegistrations {
		if strings.EqualFold(p.Username, strings.TrimSpace(username)) {
			cp := *p
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// ListPendingRegistrations returns pending registrations oldest first.
func (m *Memory) ListPendingRegistrations() []model.PendingRegistration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.PendingRegistration, 0, len(m.pendingOrder))
	seen := make(map[string]bool, len(m.pendingOrder))
	for _, id := range m.pendingOrder {
		if seen[id] {
			continue
		}
		seen[id] = true
		if p := m.pendingRegistrations[id]; p != nil {
			out = append(out, *p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// DeletePendingRegistration removes a pending registration (reject).
func (m *Memory) DeletePendingRegistration(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.pendingRegistrations[id]; !ok {
		return ErrNotFound
	}
	delete(m.pendingRegistrations, id)
	for i, existing := range m.pendingOrder {
		if existing == id {
			m.pendingOrder = append(m.pendingOrder[:i], m.pendingOrder[i+1:]...)
			break
		}
	}
	return nil
}

// ApprovePendingRegistration converts a pending registration into an active
// account, preserving the original password hash and profile fields.
func (m *Memory) ApprovePendingRegistration(id string, now time.Time) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pendingRegistrations[id]
	if !ok {
		return nil, ErrNotFound
	}
	for _, a := range m.accounts {
		if strings.EqualFold(a.Username, p.Username) || strings.EqualFold(a.Handle, p.Handle) {
			return nil, ErrConflict
		}
	}
	role := model.RoleUser
	if len(m.accounts) == 0 {
		role = model.RoleAdmin
	}
	acct := &model.Account{
		ID:          model.NewID("user"),
		Username:    p.Username,
		Handle:      p.Handle,
		DisplayName: p.DisplayName,
		Bio:         p.Bio,
		AvatarURL:   p.AvatarURL,
		Role:        role,
		CreatedAt:   now.UTC(),
	}
	m.accounts[acct.ID] = acct
	m.passwords[acct.ID] = p.PasswordHash
	delete(m.pendingRegistrations, id)
	for i, existing := range m.pendingOrder {
		if existing == id {
			m.pendingOrder = append(m.pendingOrder[:i], m.pendingOrder[i+1:]...)
			break
		}
	}
	cp := *acct
	return &cp, nil
}

// CreateInviteCode stores a new invite code, rejecting duplicate codes.
func (m *Memory) CreateInviteCode(inv *model.InviteCode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.inviteCodes {
		if existing.Code == inv.Code {
			return ErrConflict
		}
	}
	cp := *inv
	m.inviteCodes[cp.ID] = &cp
	m.inviteOrder = append(m.inviteOrder, cp.ID)
	return nil
}

// GetInviteCode returns an invite by ID.
func (m *Memory) GetInviteCode(id string) (*model.InviteCode, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	inv, ok := m.inviteCodes[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *inv
	return &cp, nil
}

// GetInviteCodeByCode looks up an invite by its code value.
func (m *Memory) GetInviteCodeByCode(code string) (*model.InviteCode, error) {
	code = strings.TrimSpace(code)
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inv := range m.inviteCodes {
		if inv.Code == code {
			cp := *inv
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// ListInviteCodes returns every invite newest first.
func (m *Memory) ListInviteCodes() []model.InviteCode {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.InviteCode, 0, len(m.inviteOrder))
	seen := make(map[string]bool, len(m.inviteOrder))
	for _, id := range m.inviteOrder {
		if seen[id] {
			continue
		}
		seen[id] = true
		if inv := m.inviteCodes[id]; inv != nil {
			out = append(out, *inv)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// ConsumeInviteCode validates and increments an invite code atomically.
func (m *Memory) ConsumeInviteCode(code string, now time.Time) (*model.InviteCode, error) {
	code = strings.TrimSpace(code)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, inv := range m.inviteCodes {
		if inv.Code != code {
			continue
		}
		if !inv.Usable(now) {
			return nil, ErrForbidden
		}
		inv.UsedCount++
		cp := *inv
		return &cp, nil
	}
	return nil, ErrNotFound
}

// RefundInviteCode decrements the used count after a failed registration.
func (m *Memory) RefundInviteCode(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if inv := m.inviteCodes[id]; inv != nil && inv.UsedCount > 0 {
		inv.UsedCount--
	}
}

// RevokeInviteCode marks an invite as revoked.
func (m *Memory) RevokeInviteCode(id string, now time.Time) (*model.InviteCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.inviteCodes[id]
	if !ok {
		return nil, ErrNotFound
	}
	if inv.RevokedAt == nil {
		t := now.UTC()
		inv.RevokedAt = &t
	}
	cp := *inv
	return &cp, nil
}
