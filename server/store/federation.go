package store

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// Federation policy modes.
const (
	FederationModeOpen      = "open"
	FederationModeAllowlist = "allowlist"
)

// FederationPolicy is the instance-level federation policy managed by admins.
// Blocked/Allowed keep the legacy string lists for older clients while
// BlockedEntries/AllowedEntries carry reasons and timestamps for the managed
// admin UI.
type FederationPolicy struct {
	Mode           string                  `json:"mode"`
	Blocked        []string                `json:"blocked"`
	Allowed        []string                `json:"allowed"`
	BlockedEntries []model.FederationEntry `json:"blocked_entries,omitempty"`
	AllowedEntries []model.FederationEntry `json:"allowed_entries,omitempty"`
}

func normalizeDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	return strings.Trim(d, "/")
}

func entriesForDomains(domains map[string]bool, meta map[string]model.FederationEntry) []model.FederationEntry {
	out := make([]model.FederationEntry, 0, len(domains))
	for d := range domains {
		entry, ok := meta[d]
		if !ok {
			entry = model.FederationEntry{Domain: d}
		}
		entry.Domain = d
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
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
	return FederationPolicy{
		Mode:           mode,
		Blocked:        blocked,
		Allowed:        allowed,
		BlockedEntries: entriesForDomains(m.blockedInstances, m.blockedEntries),
		AllowedEntries: entriesForDomains(m.allowedInstances, m.allowedEntries),
	}
}

func mergeDomainEntries(domains []string, entries []model.FederationEntry, existing map[string]model.FederationEntry, actor string, now time.Time) (map[string]bool, map[string]model.FederationEntry) {
	set := make(map[string]bool)
	meta := make(map[string]model.FederationEntry)
	add := func(d, reason string, at time.Time, by string) {
		nd := normalizeDomain(d)
		if nd == "" {
			return
		}
		set[nd] = true
		prev, hasPrev := existing[nd]
		entry := prev
		entry.Domain = nd
		if reason != "" || !hasPrev {
			entry.Reason = reason
		}
		if !at.IsZero() || entry.AddedAt.IsZero() {
			entry.AddedAt = at
		} else if !hasPrev {
			entry.AddedAt = at
		}
		if by != "" || entry.AddedBy == "" {
			entry.AddedBy = by
		}
		meta[nd] = entry
	}
	for _, d := range domains {
		nd := normalizeDomain(d)
		if _, prev := existing[nd]; prev {
			e := existing[nd]
			add(d, e.Reason, e.AddedAt, e.AddedBy)
		} else {
			add(d, "", now, actor)
		}
	}
	for _, e := range entries {
		add(e.Domain, e.Reason, e.AddedAt, e.AddedBy)
		if entry, ok := meta[normalizeDomain(e.Domain)]; ok {
			if e.Reason != "" {
				entry.Reason = e.Reason
			}
			if !e.AddedAt.IsZero() {
				entry.AddedAt = e.AddedAt
			} else if entry.AddedAt.IsZero() {
				entry.AddedAt = now
			}
			if e.AddedBy != "" {
				entry.AddedBy = e.AddedBy
			} else if entry.AddedBy == "" {
				entry.AddedBy = actor
			}
			meta[normalizeDomain(e.Domain)] = entry
		}
	}
	return set, meta
}

// SetFederationPolicyDetailed replaces the federation policy while preserving
// or recording reason/author/timestamp metadata for list entries.
func (m *Memory) SetFederationPolicyDetailed(policy FederationPolicy, actor string, now time.Time) error {
	mode := strings.ToLower(strings.TrimSpace(policy.Mode))
	if mode == "" {
		mode = FederationModeOpen
	}
	if mode != FederationModeOpen && mode != FederationModeAllowlist {
		return fmt.Errorf("store: unknown federation mode %q", policy.Mode)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	blocked, blockedMeta := mergeDomainEntries(policy.Blocked, policy.BlockedEntries, m.blockedEntries, actor, now)
	allowed, allowedMeta := mergeDomainEntries(policy.Allowed, policy.AllowedEntries, m.allowedEntries, actor, now)
	m.federationMode = mode
	m.blockedInstances = blocked
	m.allowedInstances = allowed
	m.blockedEntries = blockedMeta
	m.allowedEntries = allowedMeta
	return nil
}

// SetFederationPolicy replaces the federation policy. Existing entry metadata
// for kept domains is preserved.
func (m *Memory) SetFederationPolicy(policy FederationPolicy) error {
	return m.SetFederationPolicyDetailed(policy, "", time.Time{})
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
	normalized, ok := model.NormalizeRole(role)
	if !ok {
		return ErrForbidden
	}
	role = normalized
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
