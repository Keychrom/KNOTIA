package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
)

const (
	adminReauthTTL      = 15 * time.Minute
	adminReauthHeader   = "X-Admin-Reauth"
	adminReauthMinRunes = 1
)

type adminReauthGrant struct {
	accountID string
	expiresAt time.Time
}

func (s *Server) reauthRequired() bool {
	settings := s.effectiveSettings()
	if s.settingsStore == nil && s.settingsDefaults == nil {
		return true
	}
	v, ok := settings["admin_reauth_required"]
	if !ok || strings.TrimSpace(v) == "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "0", "no", "off":
		return false
	default:
		return true
	}
}

// handleAdminReauth verifies the signed-in admin's password and issues a
// short-lived step-up token required by destructive administrative endpoints.
func (s *Server) handleAdminReauth(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len([]rune(req.Password)) < adminReauthMinRunes {
		s.writeError(w, newInvalidInput("password is required"))
		return
	}
	hash, err := s.store.GetPasswordHash(current.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, newAPIError(http.StatusForbidden, "invalid_credentials", "管理者パスワードが正しくありません"))
		return
	}
	now := s.clock().UTC()
	token := model.NewID("reauth")
	expires := now.Add(adminReauthTTL)
	s.reauthMu.Lock()
	if s.reauthTokens == nil {
		s.reauthTokens = make(map[string]adminReauthGrant)
	}
	for k, g := range s.reauthTokens {
		if !now.Before(g.expiresAt) {
			delete(s.reauthTokens, k)
		}
	}
	s.reauthTokens[token] = adminReauthGrant{accountID: current.ID, expiresAt: expires}
	s.reauthMu.Unlock()
	s.audit(current, "admin.reauth", "account", current.ID, "step-up confirmation")
	writeJSON(w, http.StatusOK, map[string]any{
		"reauth_token": token,
		"expires_at":   expires,
		"expires_in":   int(adminReauthTTL / time.Second),
	})
}

// requireAdminReauth enforces step-up confirmation on sensitive endpoints.
// When admin_reauth_required is disabled it always succeeds; otherwise the
// request must carry a valid X-Admin-Reauth token issued for the same admin.
func (s *Server) requireAdminReauth(w http.ResponseWriter, r *http.Request, current *model.Account) bool {
	if !s.reauthRequired() {
		return true
	}
	token := strings.TrimSpace(r.Header.Get(adminReauthHeader))
	if token != "" {
		now := s.clock().UTC()
		s.reauthMu.Lock()
		grant, ok := s.reauthTokens[token]
		if ok && (!now.Before(grant.expiresAt) || grant.accountID != current.ID) {
			delete(s.reauthTokens, token)
			ok = false
		}
		s.reauthMu.Unlock()
		if ok {
			return true
		}
	}
	s.writeError(w, newAPIError(http.StatusForbidden, "reauth_required", "この操作には管理者パスワードによる再認証が必要です"))
	return false
}
