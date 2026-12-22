package store

import (
	"fmt"
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// Federation policy modes.
const (
	FederationModeOpen      = "open"
	FederationModeAllowlist = "allowlist"
)

// FederationPolicy is the instance-level federation policy managed by admins.
type FederationPolicy struct {
	Mode    string   `json:"mode"`
	Blocked []string `json:"blocked"`
	Allowed []string `json:"allowed"`
}

func normalizeDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	return strings.Trim(d, "/")
}

// GetFederationPolicy returns the current federation policy.
func (m *Memory) GetFederationPolicy() FederationPolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mode := m.federationMode
	if mode == "" {
		mode = FederationModeOpen
	}
	blocked := make([]string, 0, len(m.blockedInstances))
	for d := range m.blockedInstances {
		blocked = append(blocked, d)
	}
	allowed := make([]string, 0, len(m.allowedInstances))
	for d := range m.allowedInstances {
		allowed = append(allowed, d)
	}
	sort.Strings(blocked)
	sort.Strings(allowed)
	return FederationPolicy{Mode: mode, Blocked: blocked, Allowed: allowed}
}

// SetFederationPolicy replaces the federation policy.
func (m *Memory) SetFederationPolicy(policy FederationPolicy) error {
	mode := strings.ToLower(strings.TrimSpace(policy.Mode))
	if mode == "" {
		mode = FederationModeOpen
	}
	if mode != FederationModeOpen && mode != FederationModeAllowlist {
		return fmt.Errorf("store: unknown federation mode %q", policy.Mode)
	}
	blocked := make(map[string]bool, len(policy.Blocked))
	for _, d := range policy.Blocked {
		if nd := normalizeDomain(d); nd != "" {
			blocked[nd] = true
		}
	}
	allowed := make(map[string]bool, len(policy.Allowed))
	for _, d := range policy.Allowed {
		if nd := normalizeDomain(d); nd != "" {
			allowed[nd] = true
		}
	}
	m.mu.Lock()
	m.federationMode = mode
	m.blockedInstances = blocked
	m.allowedInstances = allowed
	m.mu.Unlock()
	return nil
}

// IsInstanceAllowed reports whether federation traffic with domain is allowed
// by the current policy.
func (m *Memory) IsInstanceAllowed(domain string) bool {
	d := normalizeDomain(domain)
	if d == "" {
		return true
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.blockedInstances[d] {
		return false
	}
	if m.federationMode == FederationModeAllowlist {
		return m.allowedInstances[d]
	}
	return true
}

// UpdateAccountRole changes an account's role. Demoting the last remaining
// admin is refused with ErrConflict.
func (m *Memory) UpdateAccountRole(accountID, role string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return ErrNotFound
	}
	if role != model.RoleAdmin && role != model.RoleUser {
		return ErrForbidden
	}
	if account.Role == model.RoleAdmin && role != model.RoleAdmin {
		admins := 0
		for _, a := range m.accounts {
			if a.Role == model.RoleAdmin {
				admins++
			}
		}
		if admins <= 1 {
			return ErrConflict
		}
	}
	account.Role = role
	return nil
}
