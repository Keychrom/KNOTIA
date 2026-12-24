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

// AuditFilter narrows ListAuditFilter results. Empty fields match everything.
type AuditFilter struct {
	Query      string
	Action     string
	Actor      string
	TargetType string
	TargetID   string
	From       time.Time
	To         time.Time
	Limit      int
}

func (f AuditFilter) matches(e model.AuditEntry) bool {
	if !f.From.IsZero() && e.CreatedAt.Before(f.From) {
		return false
	}
	if !f.To.IsZero() && e.CreatedAt.After(f.To) {
		return false
	}
	if f.Action != "" && !strings.HasPrefix(strings.ToLower(e.Action), f.Action) {
		return false
	}
	if f.TargetType != "" && strings.ToLower(e.TargetType) != f.TargetType {
		return false
	}
	if f.TargetID != "" && !strings.Contains(strings.ToLower(e.TargetID), f.TargetID) {
		return false
	}
	if f.Actor != "" &&
		!strings.Contains(strings.ToLower(e.ActorID), f.Actor) &&
		!strings.Contains(strings.ToLower(e.ActorHandle), f.Actor) {
		return false
	}
	if f.Query != "" {
		haystack := strings.ToLower(strings.Join([]string{
			e.ID, e.Action, e.ActorID, e.ActorHandle, e.TargetType, e.TargetID, e.Detail,
		}, "\n"))
		for _, term := range strings.Fields(f.Query) {
			if !strings.Contains(haystack, term) {
				return false
			}
		}
	}
	return true
}

// ListAudit returns audit entries newest first, up to limit.
func (m *Memory) ListAudit(limit int) []model.AuditEntry {
	return m.ListAuditFilter(AuditFilter{Limit: limit})
}

// ListAuditFilter returns audit entries newest first matching filter, up to
// filter.Limit (0 or negative means no limit).
func (m *Memory) ListAuditFilter(filter AuditFilter) []model.AuditEntry {
	filter.Action = strings.ToLower(strings.TrimSpace(filter.Action))
	filter.Actor = strings.ToLower(strings.TrimSpace(filter.Actor))
	filter.TargetType = strings.ToLower(strings.TrimSpace(filter.TargetType))
	filter.TargetID = strings.ToLower(strings.TrimSpace(filter.TargetID))
	filter.Query = strings.ToLower(strings.TrimSpace(filter.Query))
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.AuditEntry, 0, len(m.audit))
	for i := len(m.audit) - 1; i >= 0; i-- {
		if !filter.matches(m.audit[i]) {
			continue
		}
		out = append(out, m.audit[i])
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out
}

// ListAuditActions returns the distinct audit action names, sorted.
func (m *Memory) ListAuditActions() []string {
	m.mu.RLock()
	seen := make(map[string]bool)
	for _, e := range m.audit {
		seen[e.Action] = true
	}
	m.mu.RUnlock()
	out := make([]string, 0, len(seen))
	for action := range seen {
		out = append(out, action)
	}
	sort.Strings(out)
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
