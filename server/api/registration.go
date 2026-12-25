package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// configuredRegistrationPolicy returns the admin-configured policy without
// applying the first-account bootstrap override.
func (s *Server) configuredRegistrationPolicy() string {
	value := ""
	if s.settingsStore != nil {
		if v, ok := s.settingsStore.Get("registration_policy"); ok {
			value = v
		}
	}
	if value == "" && s.settingsDefaults != nil {
		value = s.settingsDefaults["registration_policy"]
	}
	return model.NormalizeRegistrationPolicy(value)
}

// effectiveRegistrationPolicy resolves the policy actually enforced for a
// registration attempt. Before the first account exists the instance is always
// open so the initial administrator can be created.
func (s *Server) effectiveRegistrationPolicy() (configured, effective string, bootstrap bool) {
	configured = s.configuredRegistrationPolicy()
	bootstrap = len(s.store.ListAccounts()) == 0
	effective = configured
	if bootstrap {
		effective = model.RegistrationPolicyOpen
	}
	return
}

func (s *Server) registrationPolicyInfo() map[string]any {
	configured, effective, bootstrap := s.effectiveRegistrationPolicy()
	return map[string]any{
		"policy":            effective,
		"configured_policy": configured,
		"bootstrap":         bootstrap,
		"open":              effective == model.RegistrationPolicyOpen,
		"approval_required": effective == model.RegistrationPolicyApproval,
		"invite_required":   effective == model.RegistrationPolicyInvite,
		"closed":            effective == model.RegistrationPolicyClosed,
		"maintenance_mode":  s.maintenanceEnabled(),
	}
}

func (s *Server) handleRegistrationInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.registrationPolicyInfo())
}

type pendingRegistrationView struct {
	ID          string    `json:"id"`
	Username    string    `json:"username"`
	Handle      string    `json:"handle"`
	DisplayName string    `json:"display_name"`
	Bio         string    `json:"bio,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	InviteCode  string    `json:"invite_code,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

func pendingRegistrationToView(p *model.PendingRegistration) pendingRegistrationView {
	return pendingRegistrationView{
		ID:          p.ID,
		Username:    p.Username,
		Handle:      p.Handle,
		DisplayName: p.DisplayName,
		Bio:         p.Bio,
		AvatarURL:   p.AvatarURL,
		InviteCode:  p.InviteCode,
		CreatedAt:   p.CreatedAt,
	}
}

type inviteView struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Note      string     `json:"note,omitempty"`
	MaxUses   int        `json:"max_uses"`
	UsedCount int        `json:"used_count"`
	CreatedBy string     `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Active    bool       `json:"active"`
	Status    string     `json:"status"`
}

func inviteToView(inv *model.InviteCode, now time.Time) inviteView {
	status := "active"
	if inv.RevokedAt != nil {
		status = "revoked"
	} else if inv.ExpiresAt != nil && !now.Before(*inv.ExpiresAt) {
		status = "expired"
	} else if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
		status = "used_up"
	}
	return inviteView{
		ID:        inv.ID,
		Code:      inv.Code,
		Note:      inv.Note,
		MaxUses:   inv.MaxUses,
		UsedCount: inv.UsedCount,
		CreatedBy: inv.CreatedBy,
		CreatedAt: inv.CreatedAt,
		ExpiresAt: inv.ExpiresAt,
		RevokedAt: inv.RevokedAt,
		Active:    status == "active",
		Status:    status,
	}
}

func (s *Server) adminRegistrationResponse() map[string]any {
	now := s.clock().UTC()
	pending := s.store.ListPendingRegistrations()
	pendingViews := make([]pendingRegistrationView, 0, len(pending))
	for i := range pending {
		pendingViews = append(pendingViews, pendingRegistrationToView(&pending[i]))
	}
	invites := s.store.ListInviteCodes()
	inviteViews := make([]inviteView, 0, len(invites))
	for i := range invites {
		inviteViews = append(inviteViews, inviteToView(&invites[i], now))
	}
	configured, effective, bootstrap := s.effectiveRegistrationPolicy()
	return map[string]any{
		"policy":           configured,
		"effective_policy": effective,
		"bootstrap":        bootstrap,
		"pending":          pendingViews,
		"pending_count":    len(pendingViews),
		"invites":          inviteViews,
		"invites_count":    len(inviteViews),
	}
}

func (s *Server) handleAdminRegistration(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.adminRegistrationResponse())
}

func (s *Server) handleAdminUpdateRegistration(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Policy string `json:"policy"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	policy := strings.ToLower(strings.TrimSpace(req.Policy))
	if !model.IsValidRegistrationPolicy(policy) {
		s.writeError(w, newInvalidInput("policy must be one of open, approval, invite, closed"))
		return
	}
	if s.settingsStore == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "admin settings are not configured"))
		return
	}
	old := s.settingsStore.All()
	candidate := make(map[string]string, len(old))
	for k, v := range old {
		candidate[k] = v
	}
	defaultPolicy := model.RegistrationPolicyOpen
	if s.settingsDefaults != nil && s.settingsDefaults["registration_policy"] != "" {
		defaultPolicy = model.NormalizeRegistrationPolicy(s.settingsDefaults["registration_policy"])
	}
	if policy == defaultPolicy {
		delete(candidate, "registration_policy")
	} else {
		candidate["registration_policy"] = policy
	}
	if err := s.settingsStore.Replace(candidate); err != nil {
		s.writeError(w, fmt.Errorf("save settings: %w", err))
		return
	}
	if s.settingsApply != nil {
		effective := make(map[string]string, len(s.settingsDefaults)+len(candidate))
		for k, v := range s.settingsDefaults {
			effective[k] = v
		}
		for k, v := range candidate {
			effective[k] = v
		}
		if err := s.settingsApply(effective); err != nil {
			_ = s.settingsStore.Replace(old)
			s.writeError(w, fmt.Errorf("%w: %s", interop.ErrInvalidInput, err.Error()))
			return
		}
	}
	s.audit(current, "registration.policy", "instance", "", policy)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, s.adminRegistrationResponse())
}

func (s *Server) handleAdminApprovePending(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	pending, err := s.store.GetPendingRegistration(id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	account, err := s.store.ApprovePendingRegistration(id, s.clock().UTC())
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "registration.approve", "account", account.ID, pending.Username)
	s.emitWebhookEvent(model.WebhookEventAccountCreated, map[string]any{
		"account_id": account.ID, "username": account.Username,
		"handle": account.Handle, "display_name": account.DisplayName, "role": account.Role,
		"approved": true,
	})
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"account":       s.accountView(account),
		"pending_count": len(s.store.ListPendingRegistrations()),
	})
}

func (s *Server) handleAdminRejectPending(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	pending, err := s.store.GetPendingRegistration(id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.DeletePendingRegistration(id); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "registration.reject", "pending", id, pending.Username)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"rejected":      true,
		"pending_count": len(s.store.ListPendingRegistrations()),
	})
}

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	now := s.clock().UTC()
	invites := s.store.ListInviteCodes()
	views := make([]inviteView, 0, len(invites))
	for i := range invites {
		views = append(views, inviteToView(&invites[i], now))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invites": views,
		"count":   len(views),
	})
}

func (s *Server) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Note           string `json:"note"`
		MaxUses        *int   `json:"max_uses"`
		ExpiresInHours *int   `json:"expires_in_hours"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	maxUses := 1
	if req.MaxUses != nil {
		maxUses = *req.MaxUses
	}
	if maxUses < 0 || maxUses > 1000 {
		s.writeError(w, newInvalidInput("max_uses must be between 0 (unlimited) and 1000"))
		return
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 200 {
		s.writeError(w, newInvalidInput("note must be 200 characters or fewer"))
		return
	}
	now := s.clock().UTC()
	var expiresAt *time.Time
	if req.ExpiresInHours != nil {
		hours := *req.ExpiresInHours
		if hours < 1 || hours > 8760 {
			s.writeError(w, newInvalidInput("expires_in_hours must be between 1 and 8760"))
			return
		}
		t := now.Add(time.Duration(hours) * time.Hour)
		expiresAt = &t
	}
	code := "knotia-invite-" + model.RandomToken(12)
	inv := &model.InviteCode{
		ID:        model.NewID("invite"),
		Code:      code,
		Note:      note,
		MaxUses:   maxUses,
		UsedCount: 0,
		CreatedBy: current.ID,
		CreatedAt: now,
		ExpiresAt: expiresAt,
	}
	if err := s.store.CreateInviteCode(inv); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "invite.create", "invite", inv.ID, fmt.Sprintf("max_uses=%d", maxUses))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inviteToView(inv, now)})
}

func (s *Server) handleAdminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	now := s.clock().UTC()
	inv, err := s.store.RevokeInviteCode(r.PathValue("id"), now)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "invite.revoke", "invite", inv.ID, inv.Note)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{"invite": inviteToView(inv, now)})
}
