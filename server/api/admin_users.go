package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	adminPasswordResetTTL  = 30 * time.Minute
	maxAdminUserNoteRunes  = 2000
	maxDisabledReasonRunes = 500
)

// AdminUserSummaryView is an admin-only account view that includes moderation
// metadata and lightweight activity counters.
type AdminUserSummaryView struct {
	accountView
	AdminNote              string     `json:"admin_note,omitempty"`
	DisabledReason         string     `json:"disabled_reason,omitempty"`
	DisabledUntil          *time.Time `json:"disabled_until,omitempty"`
	DisabledAt             *time.Time `json:"disabled_at,omitempty"`
	LastLoginAt            *time.Time `json:"last_login_at,omitempty"`
	LastPostAt             *time.Time `json:"last_post_at,omitempty"`
	SessionCount           int        `json:"session_count"`
	TokenCount             int        `json:"token_count"`
	PasskeyCount           int        `json:"passkey_count"`
	MediaCount             int        `json:"media_count"`
	MediaBytes             int64      `json:"media_bytes"`
	TwoFactorEnabled       bool       `json:"two_factor_enabled"`
	RecoveryCodesRemaining int        `json:"recovery_codes_remaining"`
}

type adminPasskeyView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// AdminUserDetailView adds full session/token/passkey lists and recent audit
// entries. Credential material is never included.
type AdminUserDetailView struct {
	AdminUserSummaryView
	Sessions    []model.Session    `json:"sessions"`
	Tokens      []model.APIToken   `json:"tokens"`
	Passkeys    []adminPasskeyView `json:"passkeys"`
	RecentAudit []model.AuditEntry `json:"recent_audit"`
}

func (s *Server) adminUserSummary(a *model.Account) AdminUserSummaryView {
	view := s.accountView(a)
	meta := s.store.GetAdminUserMeta(a.ID)
	media := s.store.ListMedia(a.ID)
	var mediaBytes int64
	for _, m := range media {
		mediaBytes += m.Size
	}
	var lastPostAt *time.Time
	if posts := s.store.ListPostsByAuthor(a.ID, 1); len(posts) > 0 {
		t := posts[0].CreatedAt
		lastPostAt = &t
	}
	now := s.clock().UTC()
	activeSessions := 0
	for _, sess := range s.store.ListAccountSessions(a.ID) {
		if sess.ExpiresAt.After(now) {
			activeSessions++
		}
	}
	return AdminUserSummaryView{
		accountView:            view,
		AdminNote:              meta.Note,
		DisabledReason:         meta.DisabledReason,
		DisabledUntil:          meta.DisabledUntil,
		DisabledAt:             meta.DisabledAt,
		LastLoginAt:            meta.LastLoginAt,
		LastPostAt:             lastPostAt,
		SessionCount:           activeSessions,
		TokenCount:             len(s.store.ListAPITokens(a.ID)),
		PasskeyCount:           len(s.store.ListPasskeys(a.ID)),
		MediaCount:             len(media),
		MediaBytes:             mediaBytes,
		TwoFactorEnabled:       s.store.TOTPEnabled(a.ID),
		RecoveryCodesRemaining: s.store.TOTPRecoveryCodeCount(a.ID),
	}
}

func (s *Server) handleAdminUserDetail(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	if lifted, changed := s.store.LiftExpiredSuspension(targetID, now); changed && lifted != nil {
		account = lifted
	}
	summary := s.adminUserSummary(account)
	sessions := make([]model.Session, 0)
	for _, sess := range s.store.ListAccountSessions(targetID) {
		if sess.ExpiresAt.After(now) {
			sessions = append(sessions, sess)
		}
	}
	tokens := s.store.ListAPITokens(targetID)
	if tokens == nil {
		tokens = []model.APIToken{}
	}
	passkeyRows := s.store.ListPasskeys(targetID)
	passkeys := make([]adminPasskeyView, 0, len(passkeyRows))
	for _, p := range passkeyRows {
		passkeys = append(passkeys, adminPasskeyView{
			ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt,
		})
	}
	audit := s.store.ListAuditForTarget("account", targetID, 20)
	if audit == nil {
		audit = []model.AuditEntry{}
	}
	writeJSON(w, http.StatusOK, AdminUserDetailView{
		AdminUserSummaryView: summary,
		Sessions:             sessions,
		Tokens:               tokens,
		Passkeys:             passkeys,
		RecentAudit:          audit,
	})
}

func (s *Server) handleAdminRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	revoked := s.store.RevokeAccountSessions(targetID)
	s.emitWebhookEvent(model.WebhookEventSessionRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"handle":     account.Handle,
		"revoked":    revoked,
		"by_admin":   true,
		"actor_id":   current.ID,
	})
	s.audit(current, "user.revoke_sessions", "account", targetID, fmt.Sprintf("revoked=%d", revoked))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{"revoked": revoked, "account_id": account.ID})
}

func (s *Server) handleAdminRevokeUserTokens(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	revoked := s.store.RevokeAllAPITokens(targetID)
	s.emitWebhookEvent(model.WebhookEventTokenRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"revoked":    revoked,
		"by_admin":   true,
		"actor_id":   current.ID,
	})
	s.audit(current, "user.revoke_tokens", "account", targetID, fmt.Sprintf("revoked=%d", revoked))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{"revoked": revoked, "account_id": account.ID})
}

func (s *Server) handleAdminRevokeUserToken(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	tokenID := r.PathValue("tokenId")
	name := ""
	for _, t := range s.store.ListAPITokens(targetID) {
		if t.ID == tokenID {
			name = t.Name
			break
		}
	}
	if err := s.store.RevokeAPIToken(targetID, tokenID); err != nil {
		if err == store.ErrForbidden {
			s.writeError(w, store.ErrNotFound)
		} else {
			s.writeError(w, err)
		}
		return
	}
	s.emitWebhookEvent(model.WebhookEventTokenRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"token_id":   tokenID,
		"name":       name,
		"by_admin":   true,
		"actor_id":   current.ID,
	})
	s.audit(current, "user.revoke_token", "account", targetID, "token="+tokenID)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRevokeUserPasskey(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	passkeyID := r.PathValue("passkeyId")
	if err := s.store.DeletePasskey(targetID, passkeyID); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "user.revoke_passkey", "account", targetID, "passkey="+passkeyID)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	w.WriteHeader(http.StatusNoContent)
}

// handleAdminResetUserTwoFactor removes a user's TOTP secret, recovery codes
// and pending setup so they can enroll again. Existing sessions stay valid.
func (s *Server) handleAdminResetUserTwoFactor(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if targetID == current.ID {
		s.writeError(w, fmt.Errorf("%w: disable your own 2FA from your security settings", interop.ErrInvalidInput))
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	wasEnabled := s.store.TOTPEnabled(targetID)
	s.store.DisableTOTP(targetID)
	s.emitWebhookEvent(model.WebhookEventTwoFactorReset, map[string]any{
		"account_id":  account.ID,
		"username":    account.Username,
		"handle":      account.Handle,
		"was_enabled": wasEnabled,
		"by_admin":    true,
		"actor_id":    current.ID,
	})
	s.audit(current, "user.reset_2fa", "account", targetID, fmt.Sprintf("was_enabled=%t", wasEnabled))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"account_id":               account.ID,
		"was_enabled":              wasEnabled,
		"totp_enabled":             false,
		"recovery_codes_remaining": 0,
	})
}

func (s *Server) handleAdminUserPasswordReset(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("id")
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.forbidScopedAdminTarget(w, current, account) {
		return
	}
	now := s.clock().UTC()
	code, reset, err := s.store.CreatePasswordReset(targetID, now, adminPasswordResetTTL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "user.password_reset", "account", targetID,
		fmt.Sprintf("expires=%s", reset.ExpiresAt.Format(time.RFC3339)))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":       code,
		"expires_at": reset.ExpiresAt,
		"username":   account.Username,
		"note":       "この再設定コードは一度だけ表示されます。有効期限は30分です。",
	})
}

func (s *Server) handleAdminAnonymizeUser(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if !s.requireAdminReauth(w, r, current) {
		return
	}
	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	targetID := r.PathValue("id")
	if targetID == current.ID {
		s.writeError(w, fmt.Errorf("%w: you cannot anonymize your own account", interop.ErrInvalidInput))
		return
	}
	account, err := s.store.GetAccount(targetID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !strings.EqualFold(strings.TrimSpace(req.Confirm), account.Username) {
		s.writeError(w, fmt.Errorf("%w: confirm must match the account username", interop.ErrInvalidInput))
		return
	}
	updated, err := s.store.AnonymizeAccount(targetID, s.clock().UTC())
	if err != nil {
		if err == store.ErrConflict {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", "cannot anonymize the last remaining admin"))
		} else {
			s.writeError(w, err)
		}
		return
	}
	s.store.DisableTOTP(targetID)
	s.audit(current, "user.anonymize", "account", targetID, "username="+account.Username)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, s.adminUserSummary(updated))
}

func validateDisabledUntil(raw string, now time.Time) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: disabled_until must be an RFC3339 timestamp", interop.ErrInvalidInput)
	}
	if !parsed.After(now) {
		return nil, fmt.Errorf("%w: disabled_until must be in the future", interop.ErrInvalidInput)
	}
	utc := parsed.UTC()
	return &utc, nil
}

func validAdminNote(note string) error {
	if utf8.RuneCountInString(note) > maxAdminUserNoteRunes {
		return fmt.Errorf("%w: admin note is too long (max %d characters)", interop.ErrInvalidInput, maxAdminUserNoteRunes)
	}
	return nil
}

func validDisabledReason(reason string) error {
	if utf8.RuneCountInString(reason) > maxDisabledReasonRunes {
		return fmt.Errorf("%w: disabled reason is too long (max %d characters)", interop.ErrInvalidInput, maxDisabledReasonRunes)
	}
	return nil
}
