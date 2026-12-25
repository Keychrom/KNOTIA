package store

import (
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// ErrInvalidCode is returned when an email verification code is missing,
// expired or does not match.
var ErrInvalidCode = errors.New("store: invalid code")

func cloneAccountEmail(e *model.AccountEmail) *model.AccountEmail {
	if e == nil {
		return nil
	}
	cp := *e
	if e.VerifiedAt != nil {
		t := *e.VerifiedAt
		cp.VerifiedAt = &t
	}
	if e.CodeExpiresAt != nil {
		t := *e.CodeExpiresAt
		cp.CodeExpiresAt = &t
	}
	if e.LastSentAt != nil {
		t := *e.LastSentAt
		cp.LastSentAt = &t
	}
	return &cp
}

// GetAccountEmail returns the private email record for accountID, if present.
func (m *Memory) GetAccountEmail(accountID string) (*model.AccountEmail, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.accountEmails[accountID]
	if !ok || rec == nil {
		return nil, false
	}
	return cloneAccountEmail(rec), true
}

// SetPendingAccountEmail records a pending email address and its hashed
// verification code, replacing any previous pending attempt while keeping an
// existing verified address until the new one is confirmed.
func (m *Memory) SetPendingAccountEmail(accountID, email, codeHash string, expiresAt, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		rec = &model.AccountEmail{AccountID: accountID}
		m.accountEmails[accountID] = rec
	}
	nowUTC := now.UTC()
	exp := expiresAt.UTC()
	rec.PendingEmail = email
	rec.CodeHash = codeHash
	rec.CodeExpiresAt = &exp
	rec.LastSentAt = &nowUTC
	rec.UpdatedAt = nowUTC
	return cloneAccountEmail(rec), nil
}

// VerifyAccountEmail checks hashedCode against the pending verification record
// and promotes the pending address to the verified address.
func (m *Memory) VerifyAccountEmail(accountID, hashedCode string, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil || rec.PendingEmail == "" || rec.CodeHash == "" || rec.CodeExpiresAt == nil {
		return nil, ErrInvalidCode
	}
	if now.After(*rec.CodeExpiresAt) {
		return nil, ErrInvalidCode
	}
	if subtle.ConstantTimeCompare([]byte(rec.CodeHash), []byte(hashedCode)) != 1 {
		return nil, ErrInvalidCode
	}
	nowUTC := now.UTC()
	rec.Email = rec.PendingEmail
	rec.Verified = true
	rec.VerifiedAt = &nowUTC
	rec.PendingEmail = ""
	rec.CodeHash = ""
	rec.CodeExpiresAt = nil
	rec.UpdatedAt = nowUTC
	return cloneAccountEmail(rec), nil
}

// FindVerifiedAccountByEmail finds a verified account email record matching
// email (case-insensitive).
func (m *Memory) FindVerifiedAccountByEmail(email string) (*model.AccountEmail, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	key := strings.ToLower(strings.TrimSpace(email))
	if key == "" {
		return nil, false
	}
	for _, rec := range m.accountEmails {
		if rec != nil && rec.Verified && strings.EqualFold(rec.Email, key) {
			return cloneAccountEmail(rec), true
		}
	}
	return nil, false
}

// ClearAccountEmail removes the account's email record entirely.
func (m *Memory) ClearAccountEmail(accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.accountEmails, accountID)
	return nil
}
