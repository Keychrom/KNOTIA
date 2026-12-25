package store

import (
	"crypto/subtle"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// SetTOTPPending stores a pending TOTP setup secret for accountID.
func (m *Memory) SetTOTPPending(accountID, secret string, expiresAt time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.totpPending == nil {
		m.totpPending = make(map[string]*model.TOTPSetup)
	}
	m.totpPending[accountID] = &model.TOTPSetup{Secret: secret, ExpiresAt: expiresAt}
}

// GetTOTPPending returns the pending TOTP setup for accountID, if any.
func (m *Memory) GetTOTPPending(accountID string) (*model.TOTPSetup, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	pending, ok := m.totpPending[accountID]
	if !ok || pending == nil {
		return nil, false
	}
	return model.CloneTOTPSetup(pending), true
}

// ClearTOTPPending removes any pending TOTP setup for accountID.
func (m *Memory) ClearTOTPPending(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.totpPending, accountID)
}

// EnableTOTP stores the confirmed TOTP secret and recovery code hashes.
func (m *Memory) EnableTOTP(accountID, secret string, recoveryHashes []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.totpSecrets == nil {
		m.totpSecrets = make(map[string]string)
	}
	if m.totpRecovery == nil {
		m.totpRecovery = make(map[string][]string)
	}
	m.totpSecrets[accountID] = secret
	m.totpRecovery[accountID] = append([]string(nil), recoveryHashes...)
	delete(m.totpPending, accountID)
	delete(m.totpLastStep, accountID)
}

// DisableTOTP removes TOTP secrets, recovery codes, pending setup and replay
// state for accountID.
func (m *Memory) DisableTOTP(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.totpSecrets, accountID)
	delete(m.totpRecovery, accountID)
	delete(m.totpPending, accountID)
	delete(m.totpLastStep, accountID)
}

// TOTPEnabled reports whether accountID has confirmed TOTP.
func (m *Memory) TOTPEnabled(accountID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return strings.TrimSpace(m.totpSecrets[accountID]) != ""
}

// GetTOTPSecret returns the confirmed TOTP secret for accountID.
func (m *Memory) GetTOTPSecret(accountID string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	secret := m.totpSecrets[accountID]
	return secret, strings.TrimSpace(secret) != ""
}

// SetTOTPRecoveryCodes replaces the recovery code hashes for an account with
// TOTP enabled. It returns false when TOTP is not enabled.
func (m *Memory) SetTOTPRecoveryCodes(accountID string, recoveryHashes []string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(m.totpSecrets[accountID]) == "" {
		return false
	}
	if m.totpRecovery == nil {
		m.totpRecovery = make(map[string][]string)
	}
	m.totpRecovery[accountID] = append([]string(nil), recoveryHashes...)
	return true
}

// TOTPRecoveryCodeCount returns the number of unused recovery codes.
func (m *Memory) TOTPRecoveryCodeCount(accountID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.totpRecovery[accountID])
}

// ConsumeTOTPRecoveryCode removes a matching hashed recovery code. It returns
// true when the code was valid and has now been consumed.
func (m *Memory) ConsumeTOTPRecoveryCode(accountID, codeHash string) bool {
	if strings.TrimSpace(codeHash) == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	codes := m.totpRecovery[accountID]
	for i, hash := range codes {
		if subtle.ConstantTimeCompare([]byte(hash), []byte(codeHash)) == 1 {
			m.totpRecovery[accountID] = append(codes[:i], codes[i+1:]...)
			return true
		}
	}
	return false
}

// ConsumeTOTPStep records a successful TOTP time step, returning false when
// the same or an older step was already used (replay protection).
func (m *Memory) ConsumeTOTPStep(accountID string, step int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.totpLastStep == nil {
		m.totpLastStep = make(map[string]int64)
	}
	if last, ok := m.totpLastStep[accountID]; ok && step <= last {
		return false
	}
	m.totpLastStep[accountID] = step
	return true
}
