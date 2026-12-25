package api_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoginAttemptTrackingAndIPLockout(t *testing.T) {
	h, advance := newSpamTestServer(t, map[string]string{
		"login_ip_failure_limit":          "3",
		"login_ip_failure_window_minutes": "15",
	})
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Only admins with audit scope can read login attempts.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated login attempts status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil, bobToken); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin login attempts status=%d", rec.Code)
	}

	// Three failed logins lock the IP under the configured limit.
	for i := 0; i < 3; i++ {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": "bob", "password": "wrong-password",
		})
		if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
			t.Fatalf("failed login %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	})
	if rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("IP-locked login: %d %s", rec.Code, rec.Body.String())
	}
	retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || retry < 1 || retry > 15*60 {
		t.Fatalf("Retry-After = %q", rec.Header().Get("Retry-After"))
	}

	// Admin listing shows attempts and the locked IP.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts?limit=100", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin login attempts: %d %s", rec.Code, rec.Body.String())
	}
	attempts, _ := out["attempts"].([]any)
	if len(attempts) != 3 || out["failed_count"].(float64) != 3 {
		t.Fatalf("login attempts = %s", rec.Body.String())
	}
	for _, raw := range attempts {
		attempt := raw.(map[string]any)
		if attempt["success"] != false || attempt["reason"] != "invalid_credentials" || attempt["username"] != "bob" || attempt["ip"] == "" {
			t.Fatalf("attempt = %v", attempt)
		}
	}
	locked, _ := out["locked_ips"].([]any)
	if len(locked) != 1 {
		t.Fatalf("locked_ips = %v", locked)
	}
	lockedIP := locked[0].(map[string]any)
	if lockedIP["failures"].(float64) != 3 || lockedIP["retry_after_seconds"].(float64) < 1 {
		t.Fatalf("locked ip = %v", lockedIP)
	}
	settingsInfo := out["settings"].(map[string]any)
	if settingsInfo["ip_failure_limit"].(float64) != 3 || settingsInfo["window_minutes"].(float64) != 15 {
		t.Fatalf("login attempt settings = %v", settingsInfo)
	}
	// failed_only filter still returns the failures.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts?failed_only=1", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["attempts"].([]any)) != 3 {
		t.Fatalf("failed_only attempts: %d %s", rec.Code, rec.Body.String())
	}

	// Clearing attempts unlocks the IP and records an audit entry.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/login-attempts", nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("clear login attempts: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["attempts"].([]any)) != 0 || len(out["locked_ips"].([]any)) != 0 {
		t.Fatalf("after clear: %d %s", rec.Code, rec.Body.String())
	}
	// Advance past the 5-minute login limiter window and log in successfully.
	advance(6 * time.Minute)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login after clear: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list after success: %d %s", rec.Code, rec.Body.String())
	}
	attempts = out["attempts"].([]any)
	if len(attempts) != 1 || attempts[0].(map[string]any)["success"] != true || attempts[0].(map[string]any)["reason"] != "password" {
		t.Fatalf("successful attempt = %v", attempts)
	}
	// failed_only hides successful attempts.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts?failed_only=1", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["attempts"].([]any)) != 0 {
		t.Fatalf("failed_only after success: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLoginIPLockoutWindowExpiry(t *testing.T) {
	h, advance := newSpamTestServer(t, map[string]string{
		"login_ip_failure_limit":          "2",
		"login_ip_failure_window_minutes": "15",
	})
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, _, _ = registerAccount(t, h, "bob")

	for i := 0; i < 2; i++ {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": "bob", "password": "wrong-password",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failed login %d: %d", i, rec.Code)
		}
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("locked login: %d %s", rec.Code, rec.Body.String())
	}
	// The IP filter narrows locked_ips and attempts.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts?ip=192.0.2.1", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["locked_ips"].([]any)) != 1 {
		t.Fatalf("ip filter: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts?ip=203.0.113.99", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["attempts"].([]any)) != 0 || len(out["locked_ips"].([]any)) != 0 {
		t.Fatalf("unmatched ip filter: %d %s", rec.Code, rec.Body.String())
	}

	// After the window passes (and the login limiter window too), login works.
	advance(16 * time.Minute)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK {
		t.Fatalf("login after window: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["locked_ips"].([]any)) != 0 {
		t.Fatalf("locked ips after window: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLoginIPFailureSettingsValidation(t *testing.T) {
	h, _ := newSpamTestServer(t, map[string]string{})
	_, adminToken, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings: %d %s", rec.Code, rec.Body.String())
	}
	foundKeys := map[string]bool{}
	for _, raw := range out["groups"].([]any) {
		group := raw.(map[string]any)
		if group["name"] != "スパム対策" {
			continue
		}
		items := group["items"].([]any)
		if len(items) != 5 {
			t.Fatalf("spam settings items = %d, want 5", len(items))
		}
		for _, itemRaw := range items {
			item := itemRaw.(map[string]any)
			foundKeys[item["key"].(string)] = true
		}
	}
	if !foundKeys["login_ip_failure_limit"] || !foundKeys["login_ip_failure_window_minutes"] {
		t.Fatalf("login settings keys missing: %v", foundKeys)
	}
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"login_ip_failure_limit": "1001"},
	}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("too large login limit: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"login_ip_failure_window_minutes": "1441"},
	}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("too large login window: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"login_ip_failure_limit": "5", "login_ip_failure_window_minutes": "30"},
	}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("save login settings: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/login-attempts", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("login attempts settings: %d %s", rec.Code, rec.Body.String())
	}
	settingsInfo := out["settings"].(map[string]any)
	if settingsInfo["ip_failure_limit"].(float64) != 5 || settingsInfo["window_minutes"].(float64) != 30 {
		t.Fatalf("updated login settings = %v", settingsInfo)
	}
	if !strings.Contains(rec.Body.String(), `"attempts":[]`) {
		t.Fatalf("empty attempts should be an array: %s", rec.Body.String())
	}
}
