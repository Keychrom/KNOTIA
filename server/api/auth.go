package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const (
	sessionCookieName = "knotia_session"
	sessionTTL        = 30 * 24 * time.Hour
)

var errUnauthenticated = errors.New("api: authentication required")

// apiError is an error with an explicit HTTP status and machine-readable code.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.message }

func newAPIError(status int, code, message string) *apiError {
	return &apiError{status: status, code: code, message: message}
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
		MaxAge:   int(sessionTTL.Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
		MaxAge:   -1,
	})
}

// isSecureRequest reports whether the client reached us over HTTPS (directly
// or through a TLS-terminating proxy such as Cloudflare Tunnel).
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func sessionTokenFromRequest(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// activeAccount loads an account and lifts a timed suspension whose expiry has
// passed. Permanent suspensions remain disabled.
func (s *Server) activeAccount(accountID string) (*model.Account, error) {
	acct, err := s.store.GetAccount(accountID)
	if err != nil {
		return nil, err
	}
	if acct.Disabled {
		if lifted, changed := s.store.LiftExpiredSuspension(accountID, s.clock().UTC()); changed && lifted != nil {
			acct = lifted
		}
	}
	return acct, nil
}

// authenticate resolves the current account from the session cookie, a bearer
// session token, or a bearer API token.
func (s *Server) authenticate(r *http.Request) (*model.Account, error) {
	token := sessionTokenFromRequest(r)
	if token == "" {
		return nil, errUnauthenticated
	}
	if sess, err := s.store.GetSession(token); err == nil {
		if acct, err := s.activeAccount(sess.AccountID); err == nil && !acct.Disabled {
			if s.accountRequiresTwoFactorEnrollment(acct) && !twoFactorEnrollmentPathAllowed(r.URL.Path) {
				return nil, errTwoFactorEnrollmentRequired()
			}
			return acct, nil
		}
		return nil, errUnauthenticated
	}
	if meta, ok := s.store.FindAPIToken(token); ok {
		if err := s.enforceAPITokenAccess(meta, r); err != nil {
			return nil, err
		}
		if acct, err := s.activeAccount(meta.AccountID); err == nil && !acct.Disabled {
			if s.accountRequiresTwoFactorEnrollment(acct) && !twoFactorEnrollmentPathAllowed(r.URL.Path) {
				return nil, errTwoFactorEnrollmentRequired()
			}
			return acct, nil
		}
	}
	return nil, errUnauthenticated
}

// requireAccount writes a 401 response and returns false when the request is
// not authenticated.
func (s *Server) requireAccount(w http.ResponseWriter, r *http.Request) (*model.Account, bool) {
	acct, err := s.authenticate(r)
	if err != nil {
		s.writeError(w, err)
		return nil, false
	}
	return acct, true
}

// handleRegister creates a new account with a password, signs it in, and
// returns a session token. The first account on an instance becomes admin.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username     string `json:"username"`
		DisplayName  string `json:"display_name"`
		Password     string `json:"password"`
		Bio          string `json:"bio"`
		AvatarURL    string `json:"avatar_url"`
		InviteCode   string `json:"invite_code"`
		CaptchaToken string `json:"captcha_token"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.registerLimiter.allow("register|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many registration attempts; try again later"))
		return
	}
	if !s.enforceCaptcha(w, r, req.CaptchaToken, "register") {
		return
	}
	_, policy, bootstrap := s.effectiveRegistrationPolicy()
	if policy == model.RegistrationPolicyClosed {
		s.writeError(w, newAPIError(http.StatusForbidden, "registration_closed", "new registrations are currently closed"))
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernamePattern.MatchString(req.Username) {
		s.writeError(w, fmt.Errorf("%w: username must match %s", interop.ErrInvalidInput, usernamePattern.String()))
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = req.Username
	}
	now := s.clock().UTC()
	handle := "@" + strings.ToLower(req.Username) + "@" + s.domain

	if policy == model.RegistrationPolicyInvite {
		code := strings.TrimSpace(req.InviteCode)
		if code == "" {
			s.writeError(w, newAPIError(http.StatusBadRequest, "invite_required", "an invite code is required to register on this instance"))
			return
		}
		found, err := s.store.GetInviteCodeByCode(code)
		if err != nil || !found.Usable(now) {
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_invite", "invite code is invalid, expired, revoked, or already used"))
			return
		}
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.writeError(w, err)
		return
	}

	if policy == model.RegistrationPolicyApproval {
		pending := &model.PendingRegistration{
			ID:           model.NewID("pending"),
			Username:     req.Username,
			Handle:       handle,
			DisplayName:  display,
			Bio:          req.Bio,
			AvatarURL:    req.AvatarURL,
			PasswordHash: hash,
			CreatedAt:    now,
		}
		if err := s.store.CreatePendingRegistration(pending); err != nil {
			s.writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pending":              true,
			"pending_registration": pendingRegistrationToView(pending),
			"message":              "登録申請を受け付けました。管理者の承認後にログインできます。",
		})
		return
	}

	var invite *model.InviteCode
	if policy == model.RegistrationPolicyInvite {
		consumed, err := s.store.ConsumeInviteCode(strings.TrimSpace(req.InviteCode), now)
		if err != nil {
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_invite", "invite code is invalid, expired, revoked, or already used"))
			return
		}
		invite = consumed
	}

	role := model.RoleUser
	if bootstrap || len(s.store.ListAccounts()) == 0 {
		role = model.RoleAdmin
	}
	account := &model.Account{
		ID:          model.NewID("user"),
		Username:    req.Username,
		Handle:      handle,
		DisplayName: display,
		Bio:         req.Bio,
		AvatarURL:   req.AvatarURL,
		Role:        role,
		CreatedAt:   now,
	}
	if err := s.store.CreateAccount(account); err != nil {
		if invite != nil {
			s.store.RefundInviteCode(invite.ID)
		}
		s.writeError(w, err)
		return
	}
	if err := s.store.SetPassword(account.ID, hash); err != nil {
		if invite != nil {
			s.store.RefundInviteCode(invite.ID)
		}
		s.writeError(w, err)
		return
	}
	meta := s.loginSessionMeta(r, account.ID, now, false)
	token, _ := s.store.CreateSessionWithMeta(account.ID, now, sessionTTL, meta)
	s.setSessionCookie(w, r, token)
	s.emitWebhookEvent(model.WebhookEventAccountCreated, map[string]any{
		"account_id": account.ID, "username": account.Username,
		"handle": account.Handle, "display_name": account.DisplayName, "role": account.Role,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"account": s.accountViewWithAuthState(account),
		"token":   token,
	})
}

// handleLogin authenticates with username and password and starts a session.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username     string `json:"username"`
		Password     string `json:"password"`
		CaptchaToken string `json:"captcha_token"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	username := strings.TrimSpace(req.Username)
	if !s.loginLimiter.allow("login|"+clientIP(r)+"|"+strings.ToLower(username), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later"))
		return
	}
	if !s.enforceCaptcha(w, r, req.CaptchaToken, "login") {
		return
	}
	now := s.clock().UTC()
	if !s.enforceLoginIPLimit(w, r, now) {
		return
	}
	badCredentials := newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
	account, err := s.store.GetAccountByUsername(username)
	if err != nil {
		// If a registration is waiting for admin approval, reveal that only when
		// the supplied password matches the stored hash.
		if pending, perr := s.store.GetPendingRegistrationByUsername(username); perr == nil && auth.VerifyPassword(req.Password, pending.PasswordHash) {
			s.recordLoginFailure(r, username, "approval_pending", now)
			s.writeError(w, newAPIError(http.StatusForbidden, "approval_pending", "this account is waiting for admin approval"))
			return
		}
		// Perform no hash check for unknown users, but keep the same response.
		s.recordLoginFailure(r, username, "invalid_credentials", now)
		s.writeError(w, badCredentials)
		return
	}
	hash, err := s.store.GetPasswordHash(account.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.recordLoginFailure(r, username, "invalid_credentials", now)
		s.writeError(w, badCredentials)
		return
	}
	if account.Disabled {
		if lifted, changed := s.store.LiftExpiredSuspension(account.ID, now); changed && lifted != nil {
			account = lifted
		}
	}
	if account.Disabled {
		s.recordLoginFailure(r, username, "account_disabled", now)
		s.writeError(w, newAPIError(http.StatusForbidden, "account_disabled", "this account has been disabled"))
		return
	}
	if s.store.TOTPEnabled(account.ID) {
		s.clearLoginFailures(r)
		s.recordLoginAttempt(r, username, true, "two_factor_required", now)
		challengeToken, expiresAt := s.createTOTPChallenge(account.ID, now)
		writeJSON(w, http.StatusOK, map[string]any{
			"totp_required":   true,
			"challenge_token": challengeToken,
			"expires_at":      expiresAt,
		})
		return
	}
	s.clearLoginFailures(r)
	s.recordLoginAttempt(r, username, true, "password", now)
	s.store.RecordLogin(account.ID, now)
	meta := s.loginSessionMeta(r, account.ID, now, true)
	token, sess := s.store.CreateSessionWithMeta(account.ID, now, sessionTTL, meta)
	s.setSessionCookie(w, r, token)
	s.emitLoginAlert(account, r, "パスワード", meta.NewDevice)
	s.emitSessionCreatedWebhook(account, "password", sess)
	writeJSON(w, http.StatusOK, map[string]any{
		"account": s.accountViewWithAuthState(account),
		"token":   token,
	})
}

// handleLogout deletes the current session (cookie or bearer) and clears the
// session cookie.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := sessionTokenFromRequest(r); token != "" {
		s.store.DeleteSession(token)
	}
	s.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// handlePasswordReset consumes an administrator-issued one-time reset code,
// sets a new password and revokes existing sessions and API tokens.
func (s *Server) handlePasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	username := strings.TrimSpace(req.Username)
	code := strings.TrimSpace(req.Code)
	if !s.loginLimiter.allow("reset|"+clientIP(r)+"|"+strings.ToLower(username), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many password reset attempts; try again later"))
		return
	}
	if username == "" || code == "" {
		s.writeError(w, newInvalidInput("username and code are required"))
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	invalid := newAPIError(http.StatusBadRequest, "invalid_reset_code", "password reset code is invalid or expired")
	account, err := s.store.GetAccountByUsername(username)
	if err != nil {
		s.writeError(w, invalid)
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.ResetPasswordWithToken(account.ID, code, hash, s.clock().UTC()); err != nil {
		s.writeError(w, invalid)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"message": "パスワードを再設定しました。新しいパスワードでログインしてください。",
	})
}

// handleMe returns the authenticated account.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.accountViewWithAuthState(account))
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	tokens := s.store.ListAPITokens(account.ID)
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "count": len(tokens)})
}

func validateAPITokenScopes(raw []string, role string) ([]string, error) {
	seen := map[string]bool{}
	scopes := make([]string, 0, len(raw))
	for _, item := range raw {
		scope := strings.ToLower(strings.TrimSpace(item))
		if scope == "" {
			continue
		}
		if !model.IsValidAPITokenScope(scope) {
			return nil, newInvalidInput("scopes may only contain read, write and admin")
		}
		if scope == model.APITokenScopeAdmin && !isAdminRoleName(role) {
			return nil, newInvalidInput("admin scope requires an admin role")
		}
		if seen[scope] {
			continue
		}
		seen[scope] = true
		scopes = append(scopes, scope)
	}
	if len(scopes) == 0 {
		return nil, newInvalidInput("scopes must include at least one scope")
	}
	return scopes, nil
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Name          string    `json:"name"`
		Scopes        *[]string `json:"scopes"`
		AllowedIPs    *[]string `json:"allowed_ips"`
		ExpiresInDays *int      `json:"expires_in_days"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "API token"
	}
	if len([]rune(name)) > 100 {
		s.writeError(w, newInvalidInput("token name is too long (max 100 characters)"))
		return
	}
	var scopes []string
	if req.Scopes != nil {
		validated, err := validateAPITokenScopes(*req.Scopes, account.Role)
		if err != nil {
			s.writeError(w, err)
			return
		}
		scopes = validated
	}
	var allowedIPs []string
	if req.AllowedIPs != nil {
		normalized, err := normalizeTokenAllowedIPs(*req.AllowedIPs)
		if err != nil {
			s.writeError(w, err)
			return
		}
		allowedIPs = normalized
	}
	var expiresAt *time.Time
	if req.ExpiresInDays != nil {
		days := *req.ExpiresInDays
		if days < 1 || days > 3650 {
			s.writeError(w, newInvalidInput("expires_in_days must be between 1 and 3650"))
			return
		}
		t := s.clock().UTC().Add(time.Duration(days) * 24 * time.Hour)
		expiresAt = &t
	}
	token, meta := s.store.CreateAPITokenWithPolicy(account.ID, name, s.clock().UTC(), scopes, expiresAt, allowedIPs)
	s.emitWebhookEvent(model.WebhookEventTokenCreated, tokenWebhookData(meta))
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      token,
		"token_info": meta,
		"note":       "store this token now; it will not be shown again",
	})
}

// handleUpdateToken edits an existing API token's name, scopes, IP allowlist
// and/or expiry in place. Omitted fields keep their current values; passing
// expires_in_days=0 removes the expiry.
func (s *Server) handleUpdateToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	tokenID := strings.TrimSpace(r.PathValue("id"))
	existing, err := s.store.GetAPIToken(account.ID, tokenID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	var req struct {
		Name          *string   `json:"name"`
		Scopes        *[]string `json:"scopes"`
		AllowedIPs    *[]string `json:"allowed_ips"`
		ExpiresInDays *int      `json:"expires_in_days"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	name := existing.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			name = "API token"
		}
		if len([]rune(name)) > 100 {
			s.writeError(w, newInvalidInput("token name is too long (max 100 characters)"))
			return
		}
	}
	scopes := existing.Scopes
	if req.Scopes != nil {
		validated, err := validateAPITokenScopes(*req.Scopes, account.Role)
		if err != nil {
			s.writeError(w, err)
			return
		}
		scopes = validated
	}
	allowedIPs := existing.AllowedIPs
	if req.AllowedIPs != nil {
		normalized, err := normalizeTokenAllowedIPs(*req.AllowedIPs)
		if err != nil {
			s.writeError(w, err)
			return
		}
		allowedIPs = normalized
	}
	expiresAt := existing.ExpiresAt
	if req.ExpiresInDays != nil {
		days := *req.ExpiresInDays
		switch {
		case days == 0:
			expiresAt = nil
		case days < 1 || days > 3650:
			s.writeError(w, newInvalidInput("expires_in_days must be 0 (no expiry) or between 1 and 3650"))
			return
		default:
			t := s.clock().UTC().Add(time.Duration(days) * 24 * time.Hour)
			expiresAt = &t
		}
	}
	updated, err := s.store.UpdateAPIToken(account.ID, tokenID, name, scopes, allowedIPs, expiresAt)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.emitWebhookEvent(model.WebhookEventTokenUpdated, tokenWebhookData(updated))
	writeJSON(w, http.StatusOK, map[string]any{"token_info": updated})
}

// handleRotateToken revokes an API token and issues a replacement with the
// same name, scopes and expiry, returning the new plaintext token once.
func (s *Server) handleRotateToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	oldID := r.PathValue("id")
	token, meta, err := s.store.RotateAPIToken(account.ID, oldID, s.clock().UTC())
	if err != nil {
		s.writeError(w, err)
		return
	}
	data := tokenWebhookData(meta)
	data["previous_token_id"] = oldID
	s.emitWebhookEvent(model.WebhookEventTokenRotated, data)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      token,
		"token_info": meta,
		"note":       "store this token now; it will not be shown again",
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	tokenID := r.PathValue("id")
	name := ""
	for _, t := range s.store.ListAPITokens(account.ID) {
		if t.ID == tokenID {
			name = t.Name
			break
		}
	}
	if err := s.store.RevokeAPIToken(account.ID, tokenID); err != nil {
		s.writeError(w, err)
		return
	}
	s.emitWebhookEvent(model.WebhookEventTokenRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"token_id":   tokenID,
		"name":       name,
		"by_admin":   false,
	})
	w.WriteHeader(http.StatusNoContent)
}
