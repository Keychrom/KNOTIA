package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
)

const (
	totpIssuer          = "KNOTIA"
	totpSetupTTL        = 10 * time.Minute
	totpChallengeTTL    = 5 * time.Minute
	totpMaxAttempts     = 5
	totpRecoveryCodes   = 8
	maxTOTPChallenges   = 1024
	loginTwoFactorLimit = "login2fa"
)

type totpChallenge struct {
	AccountID string
	ExpiresAt time.Time
	Attempts  int
}

func randomChallengeToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate challenge token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func (s *Server) createTOTPChallenge(accountID string, now time.Time) (string, time.Time) {
	token, err := randomChallengeToken()
	if err != nil {
		// Extremely unlikely; fall back to a model-generated random token.
		token = model.RandomToken(24)
	}
	expiresAt := now.Add(totpChallengeTTL)
	s.totpMu.Lock()
	if s.totpChallenges == nil {
		s.totpChallenges = make(map[string]totpChallenge)
	}
	if len(s.totpChallenges) >= maxTOTPChallenges {
		for key, ch := range s.totpChallenges {
			if !now.Before(ch.ExpiresAt) {
				delete(s.totpChallenges, key)
			}
		}
	}
	s.totpChallenges[token] = totpChallenge{AccountID: accountID, ExpiresAt: expiresAt}
	s.totpMu.Unlock()
	return token, expiresAt
}

func (s *Server) getTOTPChallenge(token string, now time.Time) (totpChallenge, bool) {
	s.totpMu.Lock()
	defer s.totpMu.Unlock()
	ch, ok := s.totpChallenges[token]
	if !ok {
		return totpChallenge{}, false
	}
	if !now.Before(ch.ExpiresAt) || ch.Attempts >= totpMaxAttempts {
		delete(s.totpChallenges, token)
		return totpChallenge{}, false
	}
	return ch, true
}

func (s *Server) deleteTOTPChallenge(token string) {
	s.totpMu.Lock()
	delete(s.totpChallenges, token)
	s.totpMu.Unlock()
}

func (s *Server) recordTOTPChallengeFailure(token string) {
	s.totpMu.Lock()
	defer s.totpMu.Unlock()
	ch, ok := s.totpChallenges[token]
	if !ok {
		return
	}
	ch.Attempts++
	if ch.Attempts >= totpMaxAttempts {
		delete(s.totpChallenges, token)
		return
	}
	s.totpChallenges[token] = ch
}

// handleTwoFactorStatus returns the account's TOTP state for the settings UI.
func (s *Server) handleTwoFactorStatus(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	pending, hasPending := s.store.GetTOTPPending(account.ID)
	setupPending := hasPending && pending != nil && s.clock().UTC().Before(pending.ExpiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"totp_enabled":             s.store.TOTPEnabled(account.ID),
		"recovery_codes_remaining": s.store.TOTPRecoveryCodeCount(account.ID),
		"setup_pending":            setupPending,
	})
}

// handleTOTPSetup starts TOTP enrollment and returns the secret and otpauth URI.
func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.store.TOTPEnabled(account.ID) {
		s.writeError(w, newAPIError(http.StatusConflict, "totp_already_enabled", "two-factor authentication is already enabled"))
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	expiresAt := now.Add(totpSetupTTL)
	s.store.SetTOTPPending(account.ID, secret, expiresAt)
	otpauthURL := auth.OTPAuthURL(totpIssuer, account.Username, secret)
	resp := map[string]any{
		"secret":      secret,
		"otpauth_url": otpauthURL,
		"expires_at":  expiresAt,
	}
	if svg, err := auth.QRCodeSVG(otpauthURL); err == nil {
		resp["qr_svg"] = svg
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleTOTPConfirm verifies the first code and enables TOTP, returning
// one-time recovery codes.
func (s *Server) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	pending, ok := s.store.GetTOTPPending(account.ID)
	if !ok || pending == nil || !now.Before(pending.ExpiresAt) {
		s.store.ClearTOTPPending(account.ID)
		s.writeError(w, newAPIError(http.StatusBadRequest, "totp_setup_expired", "two-factor setup has expired; start again"))
		return
	}
	if _, valid := auth.VerifyTOTPCode(pending.Secret, req.Code, now); !valid {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_totp_code", "invalid authentication code"))
		return
	}
	codes, hashes, err := auth.GenerateRecoveryCodes(totpRecoveryCodes)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.store.EnableTOTP(account.ID, pending.Secret, hashes)
	s.emitTwoFactorWebhook(model.WebhookEventTwoFactorEnabled, account, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":                  true,
		"recovery_codes":           codes,
		"recovery_codes_remaining": len(codes),
	})
}

// handleTOTPDisable turns off TOTP after confirming the password and a current
// TOTP or recovery code.
func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.store.TOTPEnabled(account.ID) {
		s.writeError(w, newAPIError(http.StatusBadRequest, "totp_not_enabled", "two-factor authentication is not enabled"))
		return
	}
	hash, err := s.store.GetPasswordHash(account.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid password"))
		return
	}
	now := s.clock().UTC()
	secret, _ := s.store.GetTOTPSecret(account.ID)
	valid := false
	usedRecovery := false
	if _, ok := auth.VerifyTOTPCode(secret, req.Code, now); ok {
		valid = true
	} else if s.store.ConsumeTOTPRecoveryCode(account.ID, auth.HashRecoveryCode(req.Code)) {
		valid = true
		usedRecovery = true
	}
	if !valid {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_totp_code", "invalid authentication or recovery code"))
		return
	}
	s.store.DisableTOTP(account.ID)
	s.emitTwoFactorWebhook(model.WebhookEventTwoFactorDisabled, account, map[string]any{"used_recovery_code": usedRecovery})
	writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
}

// handleTOTPRegenerateRecoveryCodes replaces all recovery codes after
// confirming the account password plus a current TOTP or unused recovery code.
func (s *Server) handleTOTPRegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.twoFactorLimiter.allow("totp-recovery|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later"))
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.store.TOTPEnabled(account.ID) {
		s.writeError(w, newAPIError(http.StatusBadRequest, "totp_not_enabled", "two-factor authentication is not enabled"))
		return
	}
	hash, err := s.store.GetPasswordHash(account.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid password"))
		return
	}
	now := s.clock().UTC()
	secret, _ := s.store.GetTOTPSecret(account.ID)
	valid := false
	if _, ok := auth.VerifyTOTPCode(secret, req.Code, now); ok {
		valid = true
	} else if s.store.ConsumeTOTPRecoveryCode(account.ID, auth.HashRecoveryCode(req.Code)) {
		valid = true
	}
	if !valid {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_totp_code", "invalid authentication or recovery code"))
		return
	}
	codes, hashes, err := auth.GenerateRecoveryCodes(totpRecoveryCodes)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !s.store.SetTOTPRecoveryCodes(account.ID, hashes) {
		s.writeError(w, newAPIError(http.StatusBadRequest, "totp_not_enabled", "two-factor authentication is not enabled"))
		return
	}
	s.emitTwoFactorWebhook(model.WebhookEventTwoFactorRecoveryRegenerated, account, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":                  true,
		"recovery_codes":           codes,
		"recovery_codes_remaining": len(codes),
	})
}

// handleLoginTwoFactor completes a password login by verifying a TOTP or
// one-time recovery code against the challenge issued by handleLogin.
func (s *Server) handleLoginTwoFactor(w http.ResponseWriter, r *http.Request) {
	if !s.twoFactorLimiter.allow(loginTwoFactorLimit+"|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later"))
		return
	}
	var req struct {
		ChallengeToken string `json:"challenge_token"`
		Code           string `json:"code"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	token := strings.TrimSpace(req.ChallengeToken)
	code := strings.TrimSpace(req.Code)
	if token == "" || code == "" {
		s.writeError(w, newInvalidInput("challenge_token and code are required"))
		return
	}
	now := s.clock().UTC()
	challenge, ok := s.getTOTPChallenge(token, now)
	if !ok {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_challenge", "two-factor challenge is invalid or expired"))
		return
	}
	account, err := s.store.GetAccount(challenge.AccountID)
	if err != nil {
		s.deleteTOTPChallenge(token)
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "account is unavailable"))
		return
	}
	if account.Disabled {
		if lifted, changed := s.store.LiftExpiredSuspension(account.ID, now); changed && lifted != nil {
			account = lifted
		}
	}
	if account.Disabled {
		s.deleteTOTPChallenge(token)
		s.writeError(w, newAPIError(http.StatusForbidden, "account_disabled", "this account has been disabled"))
		return
	}

	secret, enabled := s.store.GetTOTPSecret(account.ID)
	valid := false
	usedRecovery := false
	if enabled {
		if step, ok := auth.VerifyTOTPCode(secret, code, now); ok {
			if s.store.ConsumeTOTPStep(account.ID, step) {
				valid = true
			}
		}
	}
	if !valid && s.store.ConsumeTOTPRecoveryCode(account.ID, auth.HashRecoveryCode(code)) {
		valid = true
		usedRecovery = true
	}
	if !valid {
		s.recordLoginFailure(r, account.Username, "invalid_totp_code", now)
		s.recordTOTPChallengeFailure(token)
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_totp_code", "invalid authentication or recovery code"))
		return
	}
	s.deleteTOTPChallenge(token)
	s.clearLoginFailures(r)
	s.recordLoginAttempt(r, account.Username, true, "two_factor", now)
	s.store.RecordLogin(account.ID, now)
	meta := s.loginSessionMeta(r, account.ID, now, true)
	sessionToken, sess := s.store.CreateSessionWithMeta(account.ID, now, sessionTTL, meta)
	s.setSessionCookie(w, r, sessionToken)
	s.emitLoginAlert(account, r, "2段階認証", meta.NewDevice)
	method := "totp"
	if usedRecovery {
		method = "recovery_code"
	}
	s.emitSessionCreatedWebhook(account, method, sess)
	writeJSON(w, http.StatusOK, map[string]any{
		"account":                  s.accountViewWithAuthState(account),
		"token":                    sessionToken,
		"used_recovery_code":       usedRecovery,
		"recovery_codes_remaining": s.store.TOTPRecoveryCodeCount(account.ID),
	})
}

func (s *Server) registerTwoFactorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/2fa", s.handleTwoFactorStatus)
	mux.HandleFunc("POST /api/v1/auth/2fa/totp/setup", s.handleTOTPSetup)
	mux.HandleFunc("POST /api/v1/auth/2fa/totp/confirm", s.handleTOTPConfirm)
	mux.HandleFunc("POST /api/v1/auth/2fa/totp/disable", s.handleTOTPDisable)
	mux.HandleFunc("POST /api/v1/auth/2fa/totp/recovery-codes", s.handleTOTPRegenerateRecoveryCodes)
	mux.HandleFunc("POST /api/v1/auth/login/2fa", s.handleLoginTwoFactor)
}
