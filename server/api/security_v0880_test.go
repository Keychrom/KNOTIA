package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestTwoFactorPolicyAcceptsPasskey(t *testing.T) {
	h, st, srv := newTestServer(t)
	settingsStore := setupTwoFactorTestSettings(t, srv, map[string]string{
		"two_factor_policy":         "off",
		"two_factor_accept_passkey": "false",
	})
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, bobAccount := registerAccount(t, h, "bob")
	bobID := bobAccount["id"].(string)

	// The new setting is exposed in the admin settings catalog.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, aliceToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key":"two_factor_accept_passkey"`) {
		t.Fatalf("settings missing two_factor_accept_passkey: %d", rec.Code)
	}

	// Register a passkey for Alice (admin) and Bob (regular user).
	if err := st.AddPasskey(&model.Passkey{
		ID: "pk-alice", AccountID: aliceID, Name: "Alice key",
		Credential: []byte(`{"id":"alice"}`), CreatedAt: totpTestNow,
	}); err != nil {
		t.Fatalf("add alice passkey: %v", err)
	}
	if err := st.AddPasskey(&model.Passkey{
		ID: "pk-bob", AccountID: bobID, Name: "Bob key",
		Credential: []byte(`{"id":"bob"}`), CreatedAt: totpTestNow,
	}); err != nil {
		t.Fatalf("add bob passkey: %v", err)
	}

	login := func(username string) map[string]any {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": username, "password": testPassword,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s: %d %s", username, rec.Code, rec.Body.String())
		}
		return out
	}

	// Default (accept passkey off): even with a passkey, admins must enroll TOTP.
	settingsStore.Replace(map[string]string{"two_factor_policy": "admins"})
	out = login("alice")
	if acc := out["account"].(map[string]any); acc["two_factor_enrollment_required"] != true {
		t.Fatalf("alice should require enrollment when accept_passkey=false: %v", acc)
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken); rec.Code != http.StatusForbidden || errorCode(t, out) != "two_factor_enrollment_required" {
		t.Fatalf("restricted alice status=%d body=%s", rec.Code, rec.Body.String())
	}

	// With accept_passkey enabled, the registered passkey satisfies the policy.
	settingsStore.Replace(map[string]string{"two_factor_policy": "admins", "two_factor_accept_passkey": "true"})
	out = login("alice")
	if acc := out["account"].(map[string]any); acc["two_factor_enrollment_required"] == true {
		t.Fatalf("alice should be exempt with passkey: %v", acc)
	}
	aliceLoginToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceLoginToken); rec.Code != http.StatusOK {
		t.Fatalf("alice login token with passkey status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("existing alice session should be released with passkey: %d", rec.Code)
	}

	// Policy=all with accept_passkey: Bob (passkey registered) is exempt too.
	settingsStore.Replace(map[string]string{"two_factor_policy": "all", "two_factor_accept_passkey": "true"})
	out = login("bob")
	if acc := out["account"].(map[string]any); acc["two_factor_enrollment_required"] == true {
		t.Fatalf("bob should be exempt with passkey: %v", acc)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("existing bob session should be released with passkey: %d", rec.Code)
	}

	// Turning accept_passkey off makes passkey-only accounts in scope again.
	settingsStore.Replace(map[string]string{"two_factor_policy": "all", "two_factor_accept_passkey": "false"})
	out = login("bob")
	if acc := out["account"].(map[string]any); acc["two_factor_enrollment_required"] != true {
		t.Fatalf("bob should require enrollment when accept_passkey=false: %v", acc)
	}
}

func TestAPITokenUpdate(t *testing.T) {
	h, st, _ := newTestServer(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "cli", "scopes": []string{"read"},
		"allowed_ips": []string{"203.0.113.0/24"}, "expires_in_days": 30,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	token := out["token"].(string)
	info := out["token_info"].(map[string]any)
	id := info["id"].(string)
	prefix := info["prefix"].(string)
	oldExpiry := info["expires_at"]

	// PATCH name only keeps the other fields.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{"name": "renamed"}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch name: %d %s", rec.Code, rec.Body.String())
	}
	updated := out["token_info"].(map[string]any)
	if updated["name"] != "renamed" || updated["id"] != id || updated["prefix"] != prefix || updated["expires_at"] != oldExpiry {
		t.Fatalf("name-only update: %v", updated)
	}
	if scopes := updated["scopes"].([]any); len(scopes) != 1 || scopes[0] != "read" {
		t.Fatalf("name-only scopes = %v", updated["scopes"])
	}
	if ips := updated["allowed_ips"].([]any); len(ips) != 1 || ips[0] != "203.0.113.0/24" {
		t.Fatalf("name-only allowed_ips = %v", updated["allowed_ips"])
	}

	// PATCH scopes, IP allowlist and expiry together.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{
		"scopes":          []string{"read", "write"},
		"allowed_ips":     []string{"198.51.100.0/24", "198.51.100.7"},
		"expires_in_days": 90,
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch all: %d %s", rec.Code, rec.Body.String())
	}
	updated = out["token_info"].(map[string]any)
	if updated["id"] != id || updated["prefix"] != prefix || updated["name"] != "renamed" {
		t.Fatalf("identity fields changed: %v", updated)
	}
	ips := updated["allowed_ips"].([]any)
	if len(ips) != 2 || ips[0] != "198.51.100.0/24" || ips[1] != "198.51.100.7/32" {
		t.Fatalf("updated allowed_ips = %v", ips)
	}
	newExpiry, _ := updated["expires_at"].(string)
	if newExpiry == "" || newExpiry == oldExpiry {
		t.Fatalf("expiry not extended: old=%v new=%v", oldExpiry, newExpiry)
	}
	wantExpiry := totpTestNow.Add(90 * 24 * time.Hour).Format(time.RFC3339)
	if newExpiry != wantExpiry {
		t.Fatalf("updated expiry = %q, want %q", newExpiry, wantExpiry)
	}

	// Updates take effect for the existing plaintext token immediately.
	probe := func(meth, path string, ip string, body any) (*httptest.ResponseRecorder, map[string]any) {
		headers := map[string]string{"Authorization": "Bearer " + token, "X-Forwarded-For": ip}
		if body != nil {
			return doJSONHeaders(t, h, meth, path, body, headers)
		}
		return doJSONHeaders(t, h, meth, path, nil, headers)
	}
	if rec, _ := probe(http.MethodGet, "/api/v1/notifications", "198.51.100.7", nil); rec.Code != http.StatusOK {
		t.Fatalf("updated allowed IP status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := probe(http.MethodGet, "/api/v1/notifications", "203.0.113.5", nil); rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
		t.Fatalf("old IP after update status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := probe(http.MethodPost, "/api/v1/posts", "198.51.100.7", map[string]any{"content": "updated token post"}); rec.Code != http.StatusCreated {
		t.Fatalf("write scope post status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Narrowing to read-only rejects writes.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{"scopes": []string{"read"}}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("narrow scopes: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := probe(http.MethodPost, "/api/v1/posts", "198.51.100.7", map[string]any{"content": "nope"}); rec.Code != http.StatusForbidden || errorCode(t, out) != "insufficient_token_scope" {
		t.Fatalf("read-only post status=%d body=%s", rec.Code, rec.Body.String())
	}

	// expires_in_days=0 removes the expiry.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{"expires_in_days": 0}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear expiry: %d %s", rec.Code, rec.Body.String())
	}
	if exp, ok := out["token_info"].(map[string]any)["expires_at"]; ok && exp != nil {
		t.Fatalf("expiry not cleared: %v", exp)
	}

	// Validation errors.
	badBodies := []map[string]any{
		{"scopes": []string{}},
		{"scopes": []string{"root"}},
		{"expires_in_days": -1},
		{"expires_in_days": 4000},
		{"allowed_ips": []string{"bad-ip"}},
		{"name": strings.Repeat("a", 101)},
	}
	for i, body := range badBodies {
		rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, body, aliceToken)
		if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Fatalf("invalid update %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// Ownership, missing IDs and API tokens.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{"name": "stolen"}, bobToken); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account update status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/missing", map[string]any{"name": "x"}, aliceToken); rec.Code != http.StatusNotFound {
		t.Fatalf("missing update status=%d", rec.Code)
	}
	rec, out = doJSONHeaders(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+id, map[string]any{"name": "by-token"}, map[string]string{
		"Authorization": "Bearer " + token, "X-Forwarded-For": "198.51.100.7",
	})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "session_required" {
		t.Fatalf("api token update: %d %s", rec.Code, rec.Body.String())
	}

	// Non-admin cannot grant the admin scope during update.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "bob-token", "scopes": []string{"read"},
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bob token: %d %s", rec.Code, rec.Body.String())
	}
	bobTokenID := out["token_info"].(map[string]any)["id"].(string)
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+bobTokenID, map[string]any{
		"scopes": []string{"admin"},
	}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("non-admin admin scope update: %d %s", rec.Code, rec.Body.String())
	}

	// Legacy tokens keep empty scopes unless scopes are explicitly provided.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "legacy"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create legacy: %d %s", rec.Code, rec.Body.String())
	}
	legacyToken := out["token"].(string)
	legacyID := out["token_info"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+legacyID, map[string]any{
		"allowed_ips": []string{"198.51.100.7"},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch legacy IPs: %d %s", rec.Code, rec.Body.String())
	}
	legacyInfo := out["token_info"].(map[string]any)
	if _, hasScopes := legacyInfo["scopes"]; hasScopes {
		t.Fatalf("legacy scopes unexpectedly set: %v", legacyInfo)
	}
	if rec, _ := doJSONHeaders(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "legacy still full access"}, map[string]string{
		"Authorization": "Bearer " + legacyToken, "X-Forwarded-For": "198.51.100.7",
	}); rec.Code != http.StatusCreated {
		t.Fatalf("legacy full-access post status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+legacyID, map[string]any{"scopes": []string{"read"}}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch legacy to read: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSONHeaders(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "now read only"}, map[string]string{
		"Authorization": "Bearer " + legacyToken, "X-Forwarded-For": "198.51.100.7",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("legacy after read-only update status=%d", rec.Code)
	}

	// Expired tokens cannot be edited and are pruned.
	past := totpTestNow.Add(-time.Hour)
	_, expired := st.CreateAPITokenWithOptions(aliceID, "expired", totpTestNow, []string{"read"}, &past)
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+expired.ID, map[string]any{"name": "x"}, aliceToken); rec.Code != http.StatusNotFound {
		t.Fatalf("expired update status=%d", rec.Code)
	}
}
