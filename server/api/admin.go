package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// requireAdmin requires an authenticated admin account.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (*model.Account, bool) {
	acct, ok := s.requireAccount(w, r)
	if !ok {
		return nil, false
	}
	if acct.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return nil, false
	}
	return acct, true
}

func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	deliveries := s.store.ListDeliveries("")
	failed, dead, pending := 0, 0, 0
	for _, d := range deliveries {
		if d.Status == model.DeliveryFailed {
			failed++
		}
		if d.DeadLetter {
			dead++
		}
		if d.NextAttemptAt != nil {
			pending++
		}
	}
	policy := s.store.GetFederationPolicy()
	openFeedback := 0
	for _, f := range s.store.ListAllFeedback() {
		if f.Status == model.FeedbackStatusOpen {
			openFeedback++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instance":              s.domain,
		"accounts":              len(s.store.ListAccounts()),
		"posts":                 len(s.store.ListTimeline(0, "")),
		"deliveries":            len(deliveries),
		"failed_deliveries":     failed,
		"dead_letters":          dead,
		"pending_retries":       pending,
		"feedback_open":         openFeedback,
		"reports_open":          len(s.store.ListReports(model.ReportStatusOpen)),
		"pending_registrations": len(s.store.ListPendingRegistrations()),
		"registration_policy":   s.configuredRegistrationPolicy(),
		"federation":            policy,
	})
}

func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	accounts := s.store.ListAccounts()
	now := s.clock().UTC()
	views := make([]AdminUserSummaryView, 0, len(accounts))
	for i := range accounts {
		account := &accounts[i]
		if lifted, changed := s.store.LiftExpiredSuspension(account.ID, now); changed && lifted != nil {
			account = lifted
		}
		views = append(views, s.adminUserSummary(account))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": views, "count": len(views)})
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Role           string  `json:"role"`
		Disabled       *bool   `json:"disabled"`
		DisabledReason string  `json:"disabled_reason"`
		DisabledUntil  string  `json:"disabled_until"`
		AdminNote      *string `json:"admin_note"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	targetID := r.PathValue("id")
	if _, err := s.store.GetAccount(targetID); err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	changes := make([]string, 0, 3)
	if role := strings.ToLower(strings.TrimSpace(req.Role)); role != "" {
		if role != model.RoleAdmin && role != model.RoleUser {
			s.writeError(w, fmt.Errorf("%w: role must be admin or user", interop.ErrInvalidInput))
			return
		}
		if err := s.store.UpdateAccountRole(targetID, role); err != nil {
			if err == store.ErrConflict {
				s.writeError(w, newAPIError(http.StatusConflict, "conflict", "cannot demote the last remaining admin"))
			} else {
				s.writeError(w, fmt.Errorf("%w: invalid role", interop.ErrInvalidInput))
			}
			return
		}
		changes = append(changes, "role="+role)
	}
	if req.AdminNote != nil {
		note := strings.TrimSpace(*req.AdminNote)
		if err := validAdminNote(note); err != nil {
			s.writeError(w, err)
			return
		}
		if _, err := s.store.SetAdminUserNote(targetID, note, now); err != nil {
			s.writeError(w, err)
			return
		}
		changes = append(changes, "admin_note=updated")
	}
	if req.Disabled != nil {
		if *req.Disabled {
			if targetID == current.ID {
				s.writeError(w, fmt.Errorf("%w: you cannot disable your own account", interop.ErrInvalidInput))
				return
			}
			reason := strings.TrimSpace(req.DisabledReason)
			if err := validDisabledReason(reason); err != nil {
				s.writeError(w, err)
				return
			}
			until, err := validateDisabledUntil(req.DisabledUntil, now)
			if err != nil {
				s.writeError(w, err)
				return
			}
			sessions, tokens, err := s.store.SuspendAccount(targetID, reason, until, current.ID, now)
			if err != nil {
				if err == store.ErrConflict {
					s.writeError(w, newAPIError(http.StatusConflict, "conflict", "cannot disable the last remaining admin"))
				} else {
					s.writeError(w, err)
				}
				return
			}
			detail := fmt.Sprintf("disabled=true sessions_revoked=%d tokens_revoked=%d", sessions, tokens)
			if reason != "" {
				detail += " reason=" + reason
			}
			if until != nil {
				detail += " until=" + until.Format(time.RFC3339)
			}
			changes = append(changes, detail)
		} else {
			if err := s.store.UnsuspendAccount(targetID, now); err != nil {
				s.writeError(w, err)
				return
			}
			changes = append(changes, "disabled=false")
		}
	}
	updated, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(changes) > 0 {
		s.audit(current, "user.update", "account", targetID, strings.Join(changes, " "))
	}
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, s.adminUserSummary(updated))
}

func (s *Server) handleAdminFederation(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.store.GetFederationPolicy())
}

func (s *Server) handleAdminFederationUpdate(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Mode           string                  `json:"mode"`
		Blocked        []string                `json:"blocked"`
		Allowed        []string                `json:"allowed"`
		BlockedEntries []model.FederationEntry `json:"blocked_entries"`
		AllowedEntries []model.FederationEntry `json:"allowed_entries"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	for _, d := range append(append([]string{}, req.Blocked...), req.Allowed...) {
		if !validFederationDomain(d) {
			s.writeError(w, fmt.Errorf("%w: invalid instance domain %q", interop.ErrInvalidInput, d))
			return
		}
	}
	for _, entry := range append(append([]model.FederationEntry{}, req.BlockedEntries...), req.AllowedEntries...) {
		if !validFederationDomain(entry.Domain) {
			s.writeError(w, fmt.Errorf("%w: invalid instance domain %q", interop.ErrInvalidInput, entry.Domain))
			return
		}
	}
	if err := s.store.SetFederationPolicyDetailed(store.FederationPolicy{
		Mode: req.Mode, Blocked: req.Blocked, Allowed: req.Allowed,
		BlockedEntries: req.BlockedEntries, AllowedEntries: req.AllowedEntries,
	}, current.ID, s.clock().UTC()); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	s.audit(current, "federation.update", "federation", "policy",
		fmt.Sprintf("mode=%s blocked=%d allowed=%d", req.Mode, len(req.Blocked), len(req.Allowed)))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, s.store.GetFederationPolicy())
}

// handleAdminFederationBlock adds a domain to the block list atomically (used
// by the delivery/report quick actions).
func (s *Server) handleAdminFederationBlock(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Domain string `json:"domain"`
		Reason string `json:"reason"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !validFederationDomain(req.Domain) {
		s.writeError(w, fmt.Errorf("%w: invalid instance domain %q", interop.ErrInvalidInput, req.Domain))
		return
	}
	policy := s.store.GetFederationPolicy()
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	exists := false
	for _, d := range policy.Blocked {
		if strings.EqualFold(d, domain) {
			exists = true
			break
		}
	}
	if !exists {
		policy.Blocked = append(policy.Blocked, domain)
	}
	reason := strings.TrimSpace(req.Reason)
	updatedEntry := false
	for i := range policy.BlockedEntries {
		if strings.EqualFold(policy.BlockedEntries[i].Domain, domain) {
			if reason != "" {
				policy.BlockedEntries[i].Reason = reason
			}
			updatedEntry = true
			break
		}
	}
	if !updatedEntry {
		policy.BlockedEntries = append(policy.BlockedEntries, model.FederationEntry{Domain: domain, Reason: reason})
	}
	if err := s.store.SetFederationPolicyDetailed(policy, current.ID, s.clock().UTC()); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	s.audit(current, "federation.block", "federation", domain, reason)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, s.store.GetFederationPolicy())
}

func validFederationDomain(raw string) bool {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	d = strings.Trim(d, "/")
	if d == "" {
		return false
	}
	return !strings.ContainsAny(d, "/@ ?#")
}

func (s *Server) handleAdminDeliveries(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	all := s.store.ListDeliveries("")
	q := r.URL.Query()
	status := strings.TrimSpace(q.Get("status"))
	protocol := strings.TrimSpace(q.Get("protocol"))
	accountID := strings.TrimSpace(q.Get("account_id"))
	domain := strings.ToLower(strings.TrimSpace(q.Get("domain")))
	deadOnly := q.Get("dead_letter") == "1" || q.Get("dead_letter") == "true"
	limit := queryInt(r, "limit", 200, 1, 500)
	filtered := make([]model.Delivery, 0, len(all))
	for _, d := range all {
		if status != "" && d.Status != status {
			continue
		}
		if protocol != "" && string(d.Protocol) != protocol {
			continue
		}
		if accountID != "" && d.AccountID != accountID {
			continue
		}
		if domain != "" && deliveryDomain(d) != domain {
			continue
		}
		if deadOnly && !d.DeadLetter {
			continue
		}
		filtered = append(filtered, d)
		if len(filtered) >= limit {
			break
		}
	}
	summary, domains := summarizeDeliveries(all)
	writeJSON(w, http.StatusOK, map[string]any{
		"deliveries": filtered,
		"count":      len(filtered),
		"total":      len(all),
		"summary":    summary,
		"domains":    domains,
	})
}

// handleAdminRotateKNPKey rotates the instance KNP signing key. The previous
// public key remains valid for verification during the grace period.
func (s *Server) handleAdminRotateKNPKey(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if !s.requireAdminReauth(w, r, current) {
		return
	}
	if s.knpKeys == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "KNP key rotation is not available"))
		return
	}
	var req struct {
		GraceSeconds int `json:"grace_seconds"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	grace := 7 * 24 * time.Hour
	if req.GraceSeconds < 0 || req.GraceSeconds > 90*24*3600 {
		s.writeError(w, newInvalidInput("grace_seconds must be between 0 and 7776000"))
		return
	}
	if req.GraceSeconds > 0 {
		if req.GraceSeconds < 60 {
			s.writeError(w, newInvalidInput("grace_seconds must be at least 60"))
			return
		}
		grace = time.Duration(req.GraceSeconds) * time.Second
	}
	res, err := s.knpKeys.RotateKey(grace)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "knp.key.rotate", "instance", s.domain, "grace_until="+res.GraceUntil.Format(time.RFC3339))
	writeJSON(w, http.StatusOK, map[string]any{"rotation": res})
}
