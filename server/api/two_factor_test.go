package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
)

var totpTestNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func TestTOTPEnrollmentLoginRecoveryAndDisable(t *testing.T) {
	h, st, _ := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, bobAccount := registerAccount(t, h, "bob")
	bobID := bobAccount["id"].(string)
	_ = adminToken

	// Anonymous cannot read status; Bob starts without TOTP.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status=%d", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, bobToken)
	if rec.Code != http.StatusOK || out["totp_enabled"] != false || out["recovery_codes_remaining"].(float64) != 0 {
		t.Fatalf("initial status: %d %s", rec.Code, rec.Body.String())
	}

	// Start setup, confirm with a valid code.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	secret, _ := out["secret"].(string)
	otpauthURL, _ := out["otpauth_url"].(string)
	if secret == "" || !strings.HasPrefix(otpauthURL, "otpauth://totp/KNOTIA:bob?") {
		t.Fatalf("setup response = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, bobToken)
	if rec.Code != http.StatusOK || out["setup_pending"] != true {
		t.Fatalf("status during setup: %s", rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": "not-a-code"}, bobToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid confirm code status=%d body=%s", rec.Code, rec.Body.String())
	}
	code, err := auth.GenerateTOTPCode(secret, totpTestNow)
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": code}, bobToken)
	if rec.Code != http.StatusOK || out["enabled"] != true {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	recoveryRaw, _ := out["recovery_codes"].([]any)
	if len(recoveryRaw) != 8 || out["recovery_codes_remaining"].(float64) != 8 {
		t.Fatalf("confirm response codes = %v", out)
	}
	recoveryCodes := make([]string, 0, len(recoveryRaw))
	for _, item := range recoveryRaw {
		recoveryCodes = append(recoveryCodes, item.(string))
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, bobToken)
	if rec.Code != http.StatusOK || out["totp_enabled"] != true || out["recovery_codes_remaining"].(float64) != 8 {
		t.Fatalf("status after enable: %s", rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken); rec.Code != http.StatusConflict {
		t.Fatalf("setup while enabled status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Password login now requires a second factor and issues no session yet.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	})
	if rec.Code != http.StatusOK || out["totp_required"] != true {
		t.Fatalf("login challenge: %d %s", rec.Code, rec.Body.String())
	}
	if _, hasAccount := out["account"]; hasAccount {
		t.Fatalf("login challenge must not return account/session: %s", rec.Body.String())
	}
	challenge, _ := out["challenge_token"].(string)
	if challenge == "" {
		t.Fatalf("missing challenge token")
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge, "code": "000000",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong 2fa code status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Complete with a valid TOTP code.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge, "code": code,
	})
	if rec.Code != http.StatusOK || out["used_recovery_code"] != false {
		t.Fatalf("login 2fa: %d %s", rec.Code, rec.Body.String())
	}
	account, _ := out["account"].(map[string]any)
	if account["username"] != "bob" || out["token"] == "" {
		t.Fatalf("login 2fa response = %s", rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge, "code": code,
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("reused challenge status=%d", rec.Code)
	}

	// Same TOTP code cannot be replayed at the same time step.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK || out["totp_required"] != true {
		t.Fatalf("second login challenge: %d %s", rec.Code, rec.Body.String())
	}
	challenge2, _ := out["challenge_token"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge2, "code": code,
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed TOTP step status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Recovery code completes the login once and is consumed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge2, "code": strings.ToLower(recoveryCodes[0]),
	})
	if rec.Code != http.StatusOK || out["used_recovery_code"] != true || out["recovery_codes_remaining"].(float64) != 7 {
		t.Fatalf("recovery login: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	challenge3, _ := out["challenge_token"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": challenge3, "code": recoveryCodes[0],
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("reused recovery code status=%d", rec.Code)
	}

	// Disable requires password plus a valid TOTP or recovery code.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/disable", map[string]any{
		"password": "wrong-password", "code": code,
	}, bobToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disable wrong password status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/disable", map[string]any{
		"password": testPassword, "code": "000000",
	}, bobToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("disable wrong code status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/disable", map[string]any{
		"password": testPassword, "code": recoveryCodes[1],
	}, bobToken)
	if rec.Code != http.StatusOK || out["enabled"] != false {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body.String())
	}
	// Login is password-only again.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK || out["totp_required"] == true || out["token"] == "" {
		t.Fatalf("login after disable: %d %s", rec.Code, rec.Body.String())
	}

	// Expired pending setup is rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup again: %d %s", rec.Code, rec.Body.String())
	}
	expiredSecret, _ := out["secret"].(string)
	st.SetTOTPPending(bobID, expiredSecret, totpTestNow.Add(-time.Second))
	expiredCode, _ := auth.GenerateTOTPCode(expiredSecret, totpTestNow)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": expiredCode}, bobToken)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expired setup confirm status=%d body=%s", rec.Code, rec.Body.String())
	}
}
