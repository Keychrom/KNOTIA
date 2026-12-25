package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/settings"
)

func setupTwoFactorTestSettings(t *testing.T, srv interface {
	SetSettings(*settings.Store, map[string]string, func(map[string]string) error)
}, defaults map[string]string) *settings.Store {
	t.Helper()
	st, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(st, defaults, nil)
	return st
}

func TestTOTPSetupQRAndAdminReset(t *testing.T) {
	h, _, srv := newTestServer(t)
	_ = setupTwoFactorTestSettings(t, srv, map[string]string{"two_factor_policy": "off"})
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Setup includes a scannable SVG QR code alongside secret and otpauth URI.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	secret, _ := out["secret"].(string)
	svg, _ := out["qr_svg"].(string)
	if secret == "" || !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, `<path fill="#000000"`) {
		t.Fatalf("setup response missing QR: %s", rec.Body.String())
	}
	code, err := auth.GenerateTOTPCode(secret, totpTestNow)
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": code}, bobToken)
	if rec.Code != http.StatusOK || out["enabled"] != true {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}

	// Admin user summary/detail expose TOTP state.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/users/"+bobID, nil, aliceToken)
	if rec.Code != http.StatusOK || out["two_factor_enabled"] != true || out["recovery_codes_remaining"].(float64) != 8 {
		t.Fatalf("admin detail totp state: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/users", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin users: %d %s", rec.Code, rec.Body.String())
	}
	found := false
	for _, item := range out["users"].([]any) {
		u, _ := item.(map[string]any)
		if u["id"] == bobID {
			found = true
			if u["two_factor_enabled"] != true {
				t.Fatalf("admin list user missing 2FA flag: %v", u)
			}
		}
	}
	if !found {
		t.Fatalf("bob missing from admin users list")
	}

	// Self-reset through the admin API is refused (use own security settings).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+aliceID+"/2fa/reset", nil, aliceToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("self reset: %d %s", rec.Code, rec.Body.String())
	}
	// Non-admin cannot reset another account's TOTP.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/2fa/reset", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin reset status=%d", rec.Code)
	}

	// Admin resets Bob's TOTP; secret and recovery codes are removed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/2fa/reset", nil, aliceToken)
	if rec.Code != http.StatusOK || out["was_enabled"] != true || out["totp_enabled"] != false || out["recovery_codes_remaining"].(float64) != 0 {
		t.Fatalf("admin reset: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/users/"+bobID, nil, aliceToken)
	if rec.Code != http.StatusOK || out["two_factor_enabled"] != false || out["recovery_codes_remaining"].(float64) != 0 {
		t.Fatalf("detail after reset: %d %s", rec.Code, rec.Body.String())
	}
	auditFound := false
	for _, item := range out["recent_audit"].([]any) {
		if entry, _ := item.(map[string]any); entry["action"] == "user.reset_2fa" {
			auditFound = true
		}
	}
	if !auditFound {
		t.Fatalf("reset not recorded in audit: %v", out["recent_audit"])
	}
	// Existing Bob session remains valid and password login no longer requires 2FA.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("bob session after reset status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	})
	if rec.Code != http.StatusOK || out["totp_required"] == true || out["token"] == "" {
		t.Fatalf("login after reset: %d %s", rec.Code, rec.Body.String())
	}
	// Resetting again is idempotent and reports was_enabled=false.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/2fa/reset", nil, aliceToken)
	if rec.Code != http.StatusOK || out["was_enabled"] != false {
		t.Fatalf("second reset: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTwoFactorPolicyEnforcement(t *testing.T) {
	h, _, srv := newTestServer(t)
	settingsStore := setupTwoFactorTestSettings(t, srv, map[string]string{"two_factor_policy": "off"})
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	_ = aliceID
	_ = settingsStore

	// Settings catalog advertises the policy; invalid values are rejected.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, aliceToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key":"two_factor_policy"`) {
		t.Fatalf("settings missing two_factor_policy: %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]string{"two_factor_policy": "nope"},
	}, aliceToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid policy status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Legacy API token for Bob created before the policy takes effect.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "pre-policy"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bob token: %d %s", rec.Code, rec.Body.String())
	}
	bobAPIToken := out["token"].(string)

	// ---- Policy: admins ----
	if err := settingsStore.Replace(map[string]string{"two_factor_policy": "admins"}); err != nil {
		t.Fatalf("set admins policy: %v", err)
	}
	// Alice's existing admin session is restricted to enrollment endpoints.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "two_factor_enrollment_required" {
		t.Fatalf("restricted admin timeline: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, aliceToken)
	if rec.Code != http.StatusOK || out["two_factor_enrollment_required"] != true {
		t.Fatalf("restricted me: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("restricted 2fa status=%d", rec.Code)
	}
	// Regular user Bob is not affected.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("bob timeline under admins policy status=%d", rec.Code)
	}
	// Alice logs in again: gets a session with the enrollment flag.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("alice login: %d %s", rec.Code, rec.Body.String())
	}
	aliceAccount, _ := out["account"].(map[string]any)
	if aliceAccount["two_factor_enrollment_required"] != true {
		t.Fatalf("alice login missing enrollment flag: %s", rec.Body.String())
	}
	loopbackToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "blocked"}, loopbackToken); rec.Code != http.StatusForbidden {
		t.Fatalf("restricted post status=%d", rec.Code)
	}
	// Enrollment works with the restricted session and lifts the restriction.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, loopbackToken)
	if rec.Code != http.StatusOK || out["qr_svg"] == nil {
		t.Fatalf("alice setup: %d %s", rec.Code, rec.Body.String())
	}
	aliceSecret := out["secret"].(string)
	aliceCode, _ := auth.GenerateTOTPCode(aliceSecret, totpTestNow)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": aliceCode}, loopbackToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice confirm: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, loopbackToken); rec.Code != http.StatusOK {
		t.Fatalf("enrolled admin timeline status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, loopbackToken)
	if rec.Code != http.StatusOK || out["two_factor_enrollment_required"] == true {
		t.Fatalf("enrolled me: %d %s", rec.Code, rec.Body.String())
	}
	// Next password login requires the TOTP challenge.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword,
	})
	if rec.Code != http.StatusOK || out["totp_required"] != true {
		t.Fatalf("enrolled login challenge: %d %s", rec.Code, rec.Body.String())
	}
	nextCode, _ := auth.GenerateTOTPCode(aliceSecret, totpTestNow.Add(30*time.Second))
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
		"challenge_token": out["challenge_token"], "code": nextCode,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("alice login 2fa: %d %s", rec.Code, rec.Body.String())
	}
	account, _ := out["account"].(map[string]any)
	if account["two_factor_enrollment_required"] == true {
		t.Fatalf("2FA login account still flagged: %s", rec.Body.String())
	}

	// ---- Policy: all ----
	if err := settingsStore.Replace(map[string]string{"two_factor_policy": "all"}); err != nil {
		t.Fatalf("set all policy: %v", err)
	}
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"session", bobToken},
		{"api-token", bobAPIToken},
	} {
		rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, tc.token)
		if rec.Code != http.StatusForbidden || errorCode(t, out) != "two_factor_enrollment_required" {
			t.Fatalf("bob %s timeline under all policy: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("enrolled alice still blocked under all policy: %d", rec.Code)
	}
	// Bob enrolls; both his session and pre-existing API token work again.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob setup: %d %s", rec.Code, rec.Body.String())
	}
	bobSecret := out["secret"].(string)
	bobCode, _ := auth.GenerateTOTPCode(bobSecret, totpTestNow)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": bobCode}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("bob confirm: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("bob timeline after enroll status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobAPIToken); rec.Code != http.StatusOK {
		t.Fatalf("bob api token after enroll status=%d", rec.Code)
	}

	// ---- Policy: off ----
	if err := settingsStore.Replace(map[string]string{"two_factor_policy": "off"}); err != nil {
		t.Fatalf("set off policy: %v", err)
	}
	_, charlieToken, charlieAccount := registerAccount(t, h, "charlie")
	if charlieAccount["two_factor_enrollment_required"] == true {
		t.Fatalf("off policy should not flag registration: %v", charlieAccount)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "charlie", "password": testPassword,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("charlie login: %d %s", rec.Code, rec.Body.String())
	}
	charlie, _ := out["account"].(map[string]any)
	if charlie["two_factor_enrollment_required"] == true {
		t.Fatalf("off policy flagged charlie: %s", rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, charlieToken); rec.Code != http.StatusOK {
		t.Fatalf("charlie timeline status=%d", rec.Code)
	}
}
