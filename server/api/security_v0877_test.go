package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
)

func TestLoginAlertNotifications(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, _, _ = registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Registration alone does not emit a login alert.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Fatalf("initial notifications: %d %s", rec.Code, rec.Body.String())
	}
	// Failed login attempts do not emit alerts.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": "wrong-password",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("failed login status=%d", rec.Code)
	}

	// Successful password login emits a login_alert with method and IP.
	rec, out = doJSONHeaders(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	}, map[string]string{
		"User-Agent":      "KNOTIA-Alert-Test/1.0",
		"X-Forwarded-For": "203.0.113.9",
	})
	if rec.Code != http.StatusOK || out["token"] == "" {
		t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
	}
	loginToken := out["token"].(string)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, loginToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("notifications after login: %d %s", rec.Code, rec.Body.String())
	}
	items := out["notifications"].([]any)
	first := items[0].(map[string]any)
	summary, _ := first["summary"].(string)
	actor, _ := first["actor"].(map[string]any)
	if first["type"] != "login_alert" || first["read"] != false || actor["id"] != bobID ||
		!strings.Contains(summary, "203.0.113.9") || !strings.Contains(summary, "パスワード") {
		t.Fatalf("login alert notification = %v", first)
	}

	// 2FA login emits a distinct alert after the second factor succeeds.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	} else {
		secret := out["secret"].(string)
		code, _ := auth.GenerateTOTPCode(secret, totpTestNow)
		if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": code}, bobToken); rec.Code != http.StatusOK {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
		}
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": "bob", "password": testPassword,
		})
		if rec.Code != http.StatusOK || out["totp_required"] != true {
			t.Fatalf("challenge: %d %s", rec.Code, rec.Body.String())
		}
		challenge := out["challenge_token"].(string)
		nextCode, _ := auth.GenerateTOTPCode(secret, totpTestNow.Add(30*time.Second))
		if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
			"challenge_token": challenge, "code": nextCode,
		}); rec.Code != http.StatusOK {
			t.Fatalf("2fa login: %d %s", rec.Code, rec.Body.String())
		}
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("notifications after 2FA login: %d %s", rec.Code, rec.Body.String())
	}
	foundTwoFactorAlert := false
	for _, item := range out["notifications"].([]any) {
		n := item.(map[string]any)
		if n["type"] == "login_alert" && strings.Contains(n["summary"].(string), "2段階認証") {
			foundTwoFactorAlert = true
		}
	}
	if !foundTwoFactorAlert {
		t.Fatalf("2FA login alert missing: %v", out["notifications"])
	}

	// login_alert is a valid Web Push preference type.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/push/preferences", map[string]any{
		"types": map[string]bool{"login_alert": false},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("push preferences: %d %s", rec.Code, rec.Body.String())
	}
	types := out["types"].(map[string]any)
	if types["login_alert"] != false {
		t.Fatalf("login_alert preference = %v", types)
	}
}

func TestRecoveryCodeRegeneration(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, bobToken, bobAccount := registerAccount(t, h, "bob")
	_, carolToken, _ := registerAccount(t, h, "carol")
	_ = bobAccount

	// Regeneration requires TOTP to be enabled.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
		"password": testPassword, "code": "123456",
	}, carolToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "totp_not_enabled" {
		t.Fatalf("disabled regenerate: %d %s", rec.Code, rec.Body.String())
	}

	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	} else {
		secret := out["secret"].(string)
		code, _ := auth.GenerateTOTPCode(secret, totpTestNow)
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": code}, bobToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
		}
		oldCodes := make([]string, 0)
		for _, item := range out["recovery_codes"].([]any) {
			oldCodes = append(oldCodes, item.(string))
		}

		// Wrong password / wrong code are rejected.
		if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
			"password": "wrong-password", "code": code,
		}, bobToken); rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
			t.Fatalf("wrong password: %d %s", rec.Code, rec.Body.String())
		}
		if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
			"password": testPassword, "code": "000000",
		}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_totp_code" {
			t.Fatalf("wrong code: %d %s", rec.Code, rec.Body.String())
		}

		// Valid TOTP code replaces all recovery codes.
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
			"password": testPassword, "code": code,
		}, bobToken)
		if rec.Code != http.StatusOK || out["enabled"] != true || out["recovery_codes_remaining"].(float64) != 8 {
			t.Fatalf("regenerate: %d %s", rec.Code, rec.Body.String())
		}
		newRaw := out["recovery_codes"].([]any)
		if len(newRaw) != 8 {
			t.Fatalf("new recovery codes = %d", len(newRaw))
		}
		newCodes := make([]string, 0, len(newRaw))
		oldSet := map[string]bool{}
		for _, c := range oldCodes {
			oldSet[c] = true
		}
		for _, item := range newRaw {
			codeStr := item.(string)
			if oldSet[codeStr] {
				t.Fatalf("new recovery code reused old code %q", codeStr)
			}
			newCodes = append(newCodes, codeStr)
		}
		rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, bobToken)
		if rec.Code != http.StatusOK || out["recovery_codes_remaining"].(float64) != 8 {
			t.Fatalf("status after regenerate: %d %s", rec.Code, rec.Body.String())
		}

		// Old recovery codes no longer work; new ones do.
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": "bob", "password": testPassword,
		})
		if rec.Code != http.StatusOK || out["totp_required"] != true {
			t.Fatalf("login challenge: %d %s", rec.Code, rec.Body.String())
		}
		challenge := out["challenge_token"].(string)
		if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
			"challenge_token": challenge, "code": oldCodes[0],
		}); rec.Code != http.StatusUnauthorized {
			t.Fatalf("old recovery code status=%d body=%s", rec.Code, rec.Body.String())
		}
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login/2fa", map[string]any{
			"challenge_token": challenge, "code": newCodes[0],
		})
		if rec.Code != http.StatusOK || out["used_recovery_code"] != true || out["recovery_codes_remaining"].(float64) != 7 {
			t.Fatalf("new recovery code login: %d %s", rec.Code, rec.Body.String())
		}

		// Regeneration can also be confirmed with an unused recovery code.
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
			"password": testPassword, "code": newCodes[1],
		}, bobToken)
		if rec.Code != http.StatusOK || out["recovery_codes_remaining"].(float64) != 8 {
			t.Fatalf("regenerate with recovery code: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestAPITokenRotation(t *testing.T) {
	h, st, _ := newTestServer(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "cli", "scopes": []string{"read"}, "expires_in_days": 30,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	oldToken := out["token"].(string)
	oldInfo := out["token_info"].(map[string]any)
	oldID := oldInfo["id"].(string)
	originalExpiry := oldInfo["expires_at"]

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+oldID+"/rotate", nil, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rotate token: %d %s", rec.Code, rec.Body.String())
	}
	newToken := out["token"].(string)
	newInfo := out["token_info"].(map[string]any)
	if newToken == "" || newToken == oldToken || newInfo["id"] == oldID {
		t.Fatalf("rotated token did not change: %s", rec.Body.String())
	}
	if newInfo["name"] != "cli" || newInfo["expires_at"] != originalExpiry {
		t.Fatalf("rotated metadata = %v", newInfo)
	}
	scopes, _ := newInfo["scopes"].([]any)
	if len(scopes) != 1 || scopes[0] != "read" {
		t.Fatalf("rotated scopes = %v", newInfo)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, oldToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token status=%d, want 401", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, newToken); rec.Code != http.StatusOK {
		t.Fatalf("new token status=%d, want 200", rec.Code)
	}
	newID := newInfo["id"].(string)

	// Other accounts cannot rotate the token.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+newID+"/rotate", nil, bobToken); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account rotate status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/missing/rotate", nil, aliceToken); rec.Code != http.StatusNotFound {
		t.Fatalf("missing rotate status=%d", rec.Code)
	}
	// API tokens cannot use token management endpoints.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+newID+"/rotate", nil, newToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "session_required" {
		t.Fatalf("api token rotate: %d %s", rec.Code, rec.Body.String())
	}

	// Expired tokens cannot be rotated and are pruned.
	past := totpTestNow.Add(-time.Hour)
	_, expiredMeta := st.CreateAPITokenWithOptions(aliceID, "expired", totpTestNow, []string{"read"}, &past)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+expiredMeta.ID+"/rotate", nil, aliceToken); rec.Code != http.StatusNotFound {
		t.Fatalf("expired rotate status=%d", rec.Code)
	}

	// Legacy full-access tokens keep empty scopes after rotation.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "legacy"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create legacy: %d %s", rec.Code, rec.Body.String())
	}
	legacyToken := out["token"].(string)
	legacyID := out["token_info"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+legacyID+"/rotate", nil, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rotate legacy: %d %s", rec.Code, rec.Body.String())
	}
	newLegacy := out["token"].(string)
	rotatedLegacyInfo := out["token_info"].(map[string]any)
	if _, hasScopes := rotatedLegacyInfo["scopes"]; hasScopes {
		t.Fatalf("rotated legacy token should keep empty scopes: %v", rotatedLegacyInfo)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, newLegacy); rec.Code != http.StatusOK {
		t.Fatalf("new legacy token status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, legacyToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old legacy token status=%d", rec.Code)
	}
}
