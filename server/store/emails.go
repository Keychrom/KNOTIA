package store

import (
	"crypto/subtle"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// ErrInvalidCode is returned when an email verification code is missing,
// expired or does not match.
var ErrInvalidCode = errors.New("store: invalid code")

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func cloneAccountEmail(e *model.AccountEmail) *model.AccountEmail {
	if e == nil {
		return nil
	}
	cp := *e
	cp.VerifiedAt = cloneTimePtr(e.VerifiedAt)
	cp.CodeExpiresAt = cloneTimePtr(e.CodeExpiresAt)
	cp.LastSentAt = cloneTimePtr(e.LastSentAt)
	cp.DigestSince = cloneTimePtr(e.DigestSince)
	cp.DigestNotBefore = cloneTimePtr(e.DigestNotBefore)
	cp.DigestLastSentAt = cloneTimePtr(e.DigestLastSentAt)
	cp.DigestRetryAt = cloneTimePtr(e.DigestRetryAt)
	if e.QuietHours != nil {
		q := *e.QuietHours
		cp.QuietHours = &q
	} else {
		cp.QuietHours = nil
	}
	if len(e.NotifyTypes) > 0 {
		cp.NotifyTypes = make(map[string]bool, len(e.NotifyTypes))
		for k, v := range e.NotifyTypes {
			cp.NotifyTypes[k] = v
		}
	} else {
		cp.NotifyTypes = nil
	}
	if len(e.DigestQueue) > 0 {
		cp.DigestQueue = make([]model.EmailDigestEntry, len(e.DigestQueue))
		copy(cp.DigestQueue, e.DigestQueue)
	} else {
		cp.DigestQueue = nil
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

// ListAccountEmails returns a snapshot of every account email record sorted by
// account ID.
func (m *Memory) ListAccountEmails() []*model.AccountEmail {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*model.AccountEmail, 0, len(m.accountEmails))
	for _, rec := range m.accountEmails {
		if rec != nil {
			out = append(out, cloneAccountEmail(rec))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AccountID < out[j].AccountID })
	return out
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

// SetAccountEmailNotifyTypes merges per-event email notification preferences
// into the account's email record, creating the record when needed.
func (m *Memory) SetAccountEmailNotifyTypes(accountID string, prefs map[string]bool, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		rec = &model.AccountEmail{AccountID: accountID}
		m.accountEmails[accountID] = rec
	}
	if rec.NotifyTypes == nil {
		rec.NotifyTypes = make(map[string]bool)
	}
	for k, v := range prefs {
		rec.NotifyTypes[k] = v
	}
	rec.UpdatedAt = now.UTC()
	return cloneAccountEmail(rec), nil
}

// SetAccountEmailFrequency stores the account's email delivery frequency,
// creating the record when needed.
func (m *Memory) SetAccountEmailFrequency(accountID, frequency string, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		rec = &model.AccountEmail{AccountID: accountID}
		m.accountEmails[accountID] = rec
	}
	rec.Frequency = frequency
	rec.UpdatedAt = now.UTC()
	return cloneAccountEmail(rec), nil
}

// SetAccountEmailQuietHours stores the account's quiet-hours window, creating
// the record when needed.
func (m *Memory) SetAccountEmailQuietHours(accountID string, quiet model.EmailQuietHours, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		rec = &model.AccountEmail{AccountID: accountID}
		m.accountEmails[accountID] = rec
	}
	q := quiet
	rec.QuietHours = &q
	rec.UpdatedAt = now.UTC()
	return cloneAccountEmail(rec), nil
}

// QueueAccountEmailDigest appends one notification summary to the account's
// pending digest. When the queue is full the oldest entry is dropped and
// counted as overflow. A non-nil notBefore delays delivery until that time.
func (m *Memory) QueueAccountEmailDigest(accountID string, entry model.EmailDigestEntry, maxEntries int, notBefore *time.Time, now time.Time) (*model.AccountEmail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		return nil, ErrNotFound
	}
	if maxEntries < 1 {
		maxEntries = model.MaxEmailDigestEntries
	}
	nowUTC := now.UTC()
	entry.CreatedAt = entry.CreatedAt.UTC()
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = nowUTC
	}
	dropped := false
	if len(rec.DigestQueue) >= maxEntries {
		rec.DigestQueue = rec.DigestQueue[1:]
		rec.DigestOverflow++
		dropped = true
	}
	rec.DigestQueue = append(rec.DigestQueue, entry)
	if rec.DigestSince == nil || dropped || len(rec.DigestQueue) == 1 {
		t := rec.DigestQueue[0].CreatedAt
		rec.DigestSince = &t
	}
	if notBefore != nil && !notBefore.IsZero() {
		nb := notBefore.UTC()
		if rec.DigestNotBefore == nil || nb.After(*rec.DigestNotBefore) {
			rec.DigestNotBefore = &nb
		}
	}
	rec.DigestRetryAt = nil
	rec.UpdatedAt = nowUTC
	return cloneAccountEmail(rec), nil
}

// SetAccountEmailDigestNotBefore replaces (or clears, with nil) the earliest
// delivery time for queued digest entries.
func (m *Memory) SetAccountEmailDigestNotBefore(accountID string, notBefore *time.Time, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		return ErrNotFound
	}
	if notBefore == nil || notBefore.IsZero() {
		rec.DigestNotBefore = nil
	} else {
		nb := notBefore.UTC()
		rec.DigestNotBefore = &nb
	}
	rec.UpdatedAt = now.UTC()
	return nil
}

// CompleteAccountEmailDigest removes the sent prefix of the digest queue,
// keeps any notifications queued while the mail was being sent, and records
// the delivery time.
func (m *Memory) CompleteAccountEmailDigest(accountID string, sentCount, sentOverflow int, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		return ErrNotFound
	}
	if sentCount > len(rec.DigestQueue) {
		sentCount = len(rec.DigestQueue)
	}
	if sentCount > 0 {
		rec.DigestQueue = append([]model.EmailDigestEntry(nil), rec.DigestQueue[sentCount:]...)
	}
	rec.DigestOverflow -= sentOverflow
	if rec.DigestOverflow < 0 {
		rec.DigestOverflow = 0
	}
	if len(rec.DigestQueue) == 0 {
		rec.DigestQueue = nil
		rec.DigestSince = nil
		rec.DigestNotBefore = nil
		rec.DigestOverflow = 0
	} else {
		t := rec.DigestQueue[0].CreatedAt
		rec.DigestSince = &t
	}
	nowUTC := now.UTC()
	rec.DigestLastSentAt = &nowUTC
	rec.DigestRetryAt = nil
	rec.UpdatedAt = nowUTC
	return nil
}

// DeferAccountEmailDigest delays the next digest delivery attempt until
// retryAt without dropping the queued notifications.
func (m *Memory) DeferAccountEmailDigest(accountID string, retryAt, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.accountEmails[accountID]
	if rec == nil {
		return ErrNotFound
	}
	t := retryAt.UTC()
	rec.DigestRetryAt = &t
	rec.UpdatedAt = now.UTC()
	return nil
}

// ClearAccountEmail removes the account's email record entirely.
func (m *Memory) ClearAccountEmail(accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.accountEmails, accountID)
	return nil
}
