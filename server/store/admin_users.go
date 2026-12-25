package store

import (
	"sort"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
)

func cloneAdminUserMeta(meta *model.AdminUserMeta) model.AdminUserMeta {
	if meta == nil {
		return model.AdminUserMeta{}
	}
	cp := *meta
	if meta.DisabledUntil != nil {
		t := *meta.DisabledUntil
		cp.DisabledUntil = &t
	}
	if meta.DisabledAt != nil {
		t := *meta.DisabledAt
		cp.DisabledAt = &t
	}
	if meta.LastLoginAt != nil {
		t := *meta.LastLoginAt
		cp.LastLoginAt = &t
	}
	return cp
}

func (m *Memory) ensureAdminUserMetaLocked(accountID string) *model.AdminUserMeta {
	meta, ok := m.adminUserMeta[accountID]
	if !ok || meta == nil {
		meta = &model.AdminUserMeta{AccountID: accountID}
		m.adminUserMeta[accountID] = meta
	}
	return meta
}

// GetAdminUserMeta returns the administrator metadata for an account. A zero
// value is returned when none exists.
func (m *Memory) GetAdminUserMeta(accountID string) model.AdminUserMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneAdminUserMeta(m.adminUserMeta[accountID])
}

// SetAdminUserNote updates the administrator note for an account.
func (m *Memory) SetAdminUserNote(accountID, note string, at time.Time) (model.AdminUserMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return model.AdminUserMeta{}, ErrNotFound
	}
	meta := m.ensureAdminUserMetaLocked(accountID)
	meta.Note = note
	meta.UpdatedAt = at.UTC()
	return cloneAdminUserMeta(meta), nil
}

// RecordLogin stores the last successful login time for an account.
func (m *Memory) RecordLogin(accountID string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return
	}
	meta := m.ensureAdminUserMetaLocked(accountID)
	t := at.UTC()
	meta.LastLoginAt = &t
	meta.UpdatedAt = t
}

func (m *Memory) revokeSessionsLocked(accountID string) int {
	revoked := 0
	for hash, sess := range m.sessions {
		if sess != nil && sess.AccountID == accountID {
			delete(m.sessions, hash)
			revoked++
		}
	}
	return revoked
}

func (m *Memory) revokeTokensLocked(accountID string) int {
	revoked := 0
	dirty := false
	for hash, token := range m.tokens {
		if token != nil && token.AccountID == accountID {
			delete(m.tokens, hash)
			revoked++
			dirty = true
		}
	}
	if dirty {
		order := m.tokenOrder[:0]
		for _, hash := range m.tokenOrder {
			if _, ok := m.tokens[hash]; ok {
				order = append(order, hash)
			}
		}
		m.tokenOrder = order
	}
	return revoked
}

func (m *Memory) revokePasskeysLocked(accountID string) int {
	n := len(m.passkeys[accountID])
	if n > 0 {
		delete(m.passkeys, accountID)
	}
	return n
}

// SuspendAccount disables an account with an optional reason and expiry, and
// revokes all active sessions and API tokens. Disabling the last remaining
// enabled admin is refused with ErrConflict.
func (m *Memory) SuspendAccount(accountID, reason string, until *time.Time, actorID string, now time.Time) (int, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return 0, 0, ErrNotFound
	}
	if account.Role == model.RoleAdmin && !account.Disabled {
		enabledAdmins := 0
		for _, a := range m.accounts {
			if a.Role == model.RoleAdmin && !a.Disabled {
				enabledAdmins++
			}
		}
		if enabledAdmins <= 1 {
			return 0, 0, ErrConflict
		}
	}
	t := now.UTC()
	account.Disabled = true
	meta := m.ensureAdminUserMetaLocked(accountID)
	meta.DisabledReason = reason
	if until != nil {
		u := until.UTC()
		meta.DisabledUntil = &u
	} else {
		meta.DisabledUntil = nil
	}
	meta.DisabledAt = &t
	meta.DisabledBy = actorID
	meta.UpdatedAt = t
	sessions := m.revokeSessionsLocked(accountID)
	tokens := m.revokeTokensLocked(accountID)
	return sessions, tokens, nil
}

// UnsuspendAccount re-enables an account and clears suspension metadata.
func (m *Memory) UnsuspendAccount(accountID string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return ErrNotFound
	}
	account.Disabled = false
	if meta, ok := m.adminUserMeta[accountID]; ok && meta != nil {
		meta.DisabledReason = ""
		meta.DisabledUntil = nil
		meta.DisabledAt = nil
		meta.DisabledBy = ""
		meta.UpdatedAt = now.UTC()
	}
	return nil
}

// LiftExpiredSuspension re-enables an account whose timed suspension has
// elapsed. It reports whether the account was changed.
func (m *Memory) LiftExpiredSuspension(accountID string, now time.Time) (*model.Account, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, false
	}
	meta, hasMeta := m.adminUserMeta[accountID]
	if !account.Disabled || !hasMeta || meta == nil || meta.DisabledUntil == nil || now.UTC().Before(*meta.DisabledUntil) {
		cp := *account
		return &cp, false
	}
	account.Disabled = false
	meta.DisabledReason = ""
	meta.DisabledUntil = nil
	meta.DisabledAt = nil
	meta.DisabledBy = ""
	meta.UpdatedAt = now.UTC()
	cp := *account
	return &cp, true
}

// ListAccountSessions returns active and expired session metadata for an
// account without token hashes, newest first.
func (m *Memory) ListAccountSessions(accountID string) []model.Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Session, 0)
	for _, sess := range m.sessions {
		if sess != nil && sess.AccountID == accountID {
			out = append(out, *sess)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// RevokeAccountSessions deletes every session belonging to accountID.
func (m *Memory) RevokeAccountSessions(accountID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeSessionsLocked(accountID)
}

// RevokeAllAPITokens deletes every API token belonging to accountID.
func (m *Memory) RevokeAllAPITokens(accountID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeTokensLocked(accountID)
}

// RevokeAccountPasskeys deletes every passkey belonging to accountID.
func (m *Memory) RevokeAccountPasskeys(accountID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokePasskeysLocked(accountID)
}

// ListAuditForTarget returns audit entries for a specific target, newest first.
func (m *Memory) ListAuditForTarget(targetType, targetID string, limit int) []model.AuditEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.AuditEntry, 0)
	for i := len(m.audit) - 1; i >= 0; i-- {
		entry := m.audit[i]
		if entry.TargetType != targetType || entry.TargetID != targetID {
			continue
		}
		out = append(out, entry)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// CreatePasswordReset issues a one-time password reset code for an account.
// Any previous reset code for the account is invalidated.
func (m *Memory) CreatePasswordReset(accountID string, now time.Time, ttl time.Duration) (string, *model.PasswordReset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return "", nil, ErrNotFound
	}
	for hash, reset := range m.passwordResets {
		if reset != nil && reset.AccountID == accountID {
			delete(m.passwordResets, hash)
		}
	}
	token := auth.NewToken("kpr_")
	reset := &model.PasswordReset{
		AccountID: accountID,
		CreatedAt: now.UTC(),
		ExpiresAt: now.UTC().Add(ttl),
	}
	m.passwordResets[auth.HashToken(token)] = reset
	cp := *reset
	return token, &cp, nil
}

// ResetPasswordWithToken consumes a reset code, sets a new password hash, and
// revokes all existing sessions, API tokens and remaining reset codes for the
// account.
func (m *Memory) ResetPasswordWithToken(accountID, token, newHash string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accounts[accountID]; !ok {
		return ErrNotFound
	}
	hash := auth.HashToken(token)
	reset, ok := m.passwordResets[hash]
	if !ok || reset == nil || reset.AccountID != accountID || !now.UTC().Before(reset.ExpiresAt) {
		if ok && reset != nil && !now.UTC().Before(reset.ExpiresAt) {
			delete(m.passwordResets, hash)
		}
		return ErrNotFound
	}
	for h, r := range m.passwordResets {
		if r != nil && r.AccountID == accountID {
			delete(m.passwordResets, h)
		}
	}
	m.passwords[accountID] = newHash
	m.revokeSessionsLocked(accountID)
	m.revokeTokensLocked(accountID)
	return nil
}

// AnonymizeAccount permanently disables an account, clears its profile fields,
// revokes credentials, and replaces the author display name on existing posts.
// Account rows are kept so foreign references continue to resolve.
func (m *Memory) AnonymizeAccount(accountID string, now time.Time) (*model.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	if account.Role == model.RoleAdmin && !account.Disabled {
		otherAdmins := 0
		for _, a := range m.accounts {
			if a.ID != accountID && a.Role == model.RoleAdmin && !a.Disabled {
				otherAdmins++
			}
		}
		if otherAdmins == 0 {
			return nil, ErrConflict
		}
	}
	t := now.UTC()
	account.DisplayName = "削除済みユーザー"
	account.Bio = ""
	account.AvatarURL = ""
	account.HeaderURL = ""
	account.Links = nil
	account.PinnedPostID = ""
	account.Disabled = true
	meta := m.ensureAdminUserMetaLocked(accountID)
	meta.DisabledReason = "匿名化（管理者操作）"
	meta.DisabledUntil = nil
	meta.DisabledAt = &t
	meta.UpdatedAt = t
	m.revokeSessionsLocked(accountID)
	m.revokeTokensLocked(accountID)
	m.revokePasskeysLocked(accountID)
	delete(m.knownClients, accountID)
	delete(m.accountEmails, accountID)
	for hash, reset := range m.passwordResets {
		if reset != nil && reset.AccountID == accountID {
			delete(m.passwordResets, hash)
		}
	}
	for _, p := range m.posts {
		if p != nil && p.Author.LocalAccountID == accountID {
			p.Author.DisplayName = account.DisplayName
			p.Author.AvatarURL = ""
		}
	}
	cp := *account
	return &cp, nil
}
