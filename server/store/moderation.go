package store

import (
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// CreateReport stores a new moderation report.
func (m *Memory) CreateReport(r *model.Report) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *r
	m.reports[cp.ID] = &cp
	m.reportOrder = append(m.reportOrder, cp.ID)
}

// GetReport returns a report by ID.
func (m *Memory) GetReport(id string) (*model.Report, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.reports[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	return &cp, nil
}

// ListReports returns reports newest first. An empty or "all" status returns
// every report.
func (m *Memory) ListReports(status string) []model.Report {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Report, 0, len(m.reportOrder))
	for _, id := range m.reportOrder {
		r := m.reports[id]
		if r == nil {
			continue
		}
		if status != "" && status != "all" && r.Status != status {
			continue
		}
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// ResolveReport marks a report resolved or dismissed.
func (m *Memory) ResolveReport(id, status, resolvedBy, note string, at time.Time) (*model.Report, error) {
	if status != model.ReportStatusResolved && status != model.ReportStatusDismissed {
		return nil, ErrForbidden
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reports[id]
	if !ok {
		return nil, ErrNotFound
	}
	t := at
	r.Status = status
	r.ResolutionNote = note
	r.ResolvedBy = resolvedBy
	r.ResolvedAt = &t
	cp := *r
	return &cp, nil
}

// AppendAudit records an administrator action.
func (m *Memory) AppendAudit(entry model.AuditEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit = append(m.audit, entry)
}

// ListAudit returns audit entries newest first, up to limit.
func (m *Memory) ListAudit(limit int) []model.AuditEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.AuditEntry, 0, len(m.audit))
	for i := len(m.audit) - 1; i >= 0; i-- {
		out = append(out, m.audit[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// UpdateAccountDisabled enables or disables an account. Disabling the last
// enabled admin is refused with ErrConflict.
func (m *Memory) UpdateAccountDisabled(accountID string, disabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	account, ok := m.accounts[accountID]
	if !ok {
		return ErrNotFound
	}
	if disabled && account.Role == model.RoleAdmin {
		enabledAdmins := 0
		for _, a := range m.accounts {
			if a.Role == model.RoleAdmin && !a.Disabled {
				enabledAdmins++
			}
		}
		if enabledAdmins <= 1 {
			return ErrConflict
		}
	}
	account.Disabled = disabled
	return nil
}

// SearchAccounts performs a case-insensitive substring search over username,
// handle, display name and bio. Disabled accounts are excluded.
func (m *Memory) SearchAccounts(query string, limit int) []model.Account {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]model.Account, 0)
	if q == "" {
		return out
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.accounts {
		if a.Disabled {
			continue
		}
		if strings.Contains(strings.ToLower(a.Username), q) ||
			strings.Contains(strings.ToLower(a.Handle), q) ||
			strings.Contains(strings.ToLower(a.DisplayName), q) ||
			strings.Contains(strings.ToLower(a.Bio), q) {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
