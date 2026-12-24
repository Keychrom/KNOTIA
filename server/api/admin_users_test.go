package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminUserManagement(t *testing.T) {
	h, _ := newTestHandler(t)
	adminID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Bob creates an API token.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "cli"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	bobAPIToken, _ := out["token"].(string)
	if bobAPIToken == "" {
		t.Fatalf("missing API token: %v", out)
	}

	// Non-admins cannot view or manage other users.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/users/"+bobID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin user detail status=%d, want 403", rec.Code)
	}

	// Detail includes sessions, tokens and counters.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/users/"+bobID, nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("user detail: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["username"] != "bob" {
		t.Errorf("detail username = %v", out["username"])
	}
	if out["session_count"].(float64) < 1 || out["token_count"].(float64) != 1 {
		t.Errorf("detail counts = %v", out)
	}
	if len(out["sessions"].([]any)) < 1 || len(out["tokens"].([]any)) != 1 {
		t.Errorf("detail lists = %v", out)
	}

	// Admin note update is persisted and returned.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{"admin_note": "要注意ユーザー"}, adminToken)
	if rec.Code != http.StatusOK || out["admin_note"] != "要注意ユーザー" {
		t.Fatalf("set note: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Suspension with reason and future expiry revokes sessions and tokens.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{
		"disabled":        true,
		"disabled_reason": "spam",
		"disabled_until":  "2026-12-22T13:00:00Z",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("suspend: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["disabled"] != true || out["disabled_reason"] != "spam" || out["disabled_until"] == nil {
		t.Errorf("suspended view = %v", out)
	}
	if out["session_count"].(float64) != 0 || out["token_count"].(float64) != 0 {
		t.Errorf("suspension did not revoke credentials: %v", out)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken); rec.Code != http.StatusUnauthorized {
		t.Errorf("suspended session status=%d, want 401", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobAPIToken); rec.Code != http.StatusUnauthorized {
		t.Errorf("suspended API token status=%d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "account_disabled" {
		t.Errorf("suspended login: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unsuspend restores login ability.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{"disabled": false}, adminToken)
	if rec.Code != http.StatusOK || out["disabled"] == true {
		t.Fatalf("unsuspend: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK {
		t.Fatalf("login after unsuspend: status=%d body=%s", rec.Code, rec.Body.String())
	}
	loginToken, _ := out["token"].(string)

	// Admin-issued password reset code works once and revokes sessions.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/password-reset", nil, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("password reset code: status=%d body=%s", rec.Code, rec.Body.String())
	}
	code, _ := out["code"].(string)
	if !strings.HasPrefix(code, "kpr_") {
		t.Fatalf("reset code = %q", code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"username": "bob", "code": "wrong", "new_password": "newpassword123",
	})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_reset_code" {
		t.Errorf("bad reset code: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"username": "bob", "code": code, "new_password": "newpassword123",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("password reset: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusUnauthorized {
		t.Errorf("old password still works: status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": "newpassword123"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login with new password: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, loginToken); rec.Code != http.StatusUnauthorized {
		t.Errorf("session survived password reset: status=%d", rec.Code)
	}
	// The reset code cannot be reused.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"username": "bob", "code": code, "new_password": "anotherpass123",
	}); rec.Code != http.StatusBadRequest {
		t.Errorf("reused reset code status=%d, want 400", rec.Code)
	}

	// Admin can revoke sessions and tokens explicitly.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/revoke-sessions", nil, adminToken)
	if rec.Code != http.StatusOK || out["revoked"].(float64) < 1 {
		t.Errorf("revoke sessions: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Anonymization requires the exact username and step-up confirmation.
	reauth := adminReauth(t, h, adminToken)
	rec, _ = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/anonymize", map[string]any{"confirm": "wrong"}, adminToken, reauth)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("anonymize wrong confirm status=%d, want 400", rec.Code)
	}
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/anonymize", map[string]any{"confirm": "bob"}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymize: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["display_name"] != "削除済みユーザー" || out["disabled"] != true {
		t.Errorf("anonymized view = %v", out)
	}
	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+adminID+"/anonymize", map[string]any{"confirm": "alice"}, adminToken, reauth); rec.Code != http.StatusBadRequest {
		t.Errorf("self anonymize status=%d, want 400", rec.Code)
	}
}
