package api

import (
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/store"
)

// handleDeleteOwnAccount permanently anonymizes and disables the
// authenticated account after confirming the password and username. Posts are
// kept as 削除済みユーザー; sessions, API tokens, passkeys and TOTP state are
// revoked. The last remaining admin account cannot be deleted.
func (s *Server) handleDeleteOwnAccount(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.loginLimiter.allow("self-delete|"+clientIP(r)+"|"+strings.ToLower(current.Username), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many account deletion attempts; try again later"))
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Confirm), current.Username) {
		s.writeError(w, newInvalidInput("confirm must match the account username"))
		return
	}
	hash, err := s.store.GetPasswordHash(current.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid password"))
		return
	}
	if _, err := s.store.AnonymizeAccount(current.ID, s.clock().UTC()); err != nil {
		if err == store.ErrConflict {
			s.writeError(w, newAPIError(http.StatusConflict, "last_admin", "cannot delete the last remaining admin account"))
		} else {
			s.writeError(w, err)
		}
		return
	}
	s.store.DisableTOTP(current.ID)
	s.audit(current, "account.self_delete", "account", current.ID, "username="+current.Username)
	s.hub.publish("refresh", map[string]any{"topic": "accounts", "account_id": current.ID})
	s.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}
