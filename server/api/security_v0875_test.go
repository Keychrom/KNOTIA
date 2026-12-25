package api_test

import (
	"net/http"
	"testing"
)

func TestSessionManagementAPI(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Second Alice session with explicit device metadata.
	rec, out := doJSONHeaders(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword,
	}, map[string]string{
		"User-Agent":      "KNOTIA-Test-Device/1.0",
		"X-Forwarded-For": "203.0.113.5",
	})
	if rec.Code != http.StatusOK || out["token"] == "" {
		t.Fatalf("login alice: %d %s", rec.Code, rec.Body.String())
	}
	secondToken := out["token"].(string)

	// List sessions with the first token: both sessions appear; one is current.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) < 2 {
		t.Fatalf("list sessions: %d %s", rec.Code, rec.Body.String())
	}
	sessions, _ := out["sessions"].([]any)
	currentCount := 0
	var secondID string
	foundMeta := false
	for _, item := range sessions {
		s, _ := item.(map[string]any)
		if s["current"] == true {
			currentCount++
		}
		if s["user_agent"] == "KNOTIA-Test-Device/1.0" {
			secondID, _ = s["id"].(string)
			if s["ip"] != "203.0.113.5" || s["current"] == true {
				t.Fatalf("second session metadata = %v", s)
			}
			foundMeta = true
		}
	}
	if currentCount != 1 || !foundMeta || secondID == "" {
		t.Fatalf("unexpected sessions: %v", sessions)
	}

	// Bob cannot revoke Alice's session.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/sessions/"+secondID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account revoke status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Revoke the second session; its token stops working.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/sessions/"+secondID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke session: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, secondToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session token status=%d", rec.Code)
	}

	// Create another session, then revoke all others while keeping current.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("third login: %d", rec.Code)
	}
	thirdToken := out["token"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/sessions/revoke-others", nil, aliceToken)
	if rec.Code != http.StatusOK || out["revoked"].(float64) < 1 || out["count"].(float64) != 1 {
		t.Fatalf("revoke others: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, thirdToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked other session status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("current session should stay valid: %d", rec.Code)
	}

	// API tokens cannot use session management endpoints.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "read-token", "scopes": []string{"read"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	apiToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, apiToken); rec.Code != http.StatusForbidden {
		t.Fatalf("api token sessions status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/auth/sessions/"+secondID, nil, apiToken); rec.Code != http.StatusForbidden {
		t.Fatalf("api token revoke status=%d", rec.Code)
	}
}

func TestScopedAPITokenEnforcement(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, adminSession, _ := registerAccount(t, h, "alice")
	_, bobSession, _ := registerAccount(t, h, "bob")

	// Validation errors.
	badBodies := []map[string]any{
		{"name": "empty", "scopes": []string{}},
		{"name": "unknown", "scopes": []string{"root"}},
		{"name": "bad-days", "scopes": []string{"read"}, "expires_in_days": 0},
		{"name": "too-long", "scopes": []string{"read"}, "expires_in_days": 99999},
	}
	for i, body := range badBodies {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", body, bobSession)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid token body %d: status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	// Non-admin cannot request the admin scope.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "admin", "scopes": []string{"read", "write", "admin"},
	}, bobSession); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-admin admin scope status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Read-only token.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "read-only", "scopes": []string{"read", "read"}, "expires_in_days": 30,
	}, bobSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create read token: %d %s", rec.Code, rec.Body.String())
	}
	readToken := out["token"].(string)
	info, _ := out["token_info"].(map[string]any)
	if len(info["scopes"].([]any)) != 1 || info["scopes"].([]any)[0] != "read" || info["expires_at"] == nil {
		t.Fatalf("read token info = %v", info)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil, readToken); rec.Code != http.StatusOK {
		t.Fatalf("read token GET timeline status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "nope"}, readToken); rec.Code != http.StatusForbidden {
		t.Fatalf("read token POST post status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/tokens", nil, readToken); rec.Code != http.StatusForbidden {
		t.Fatalf("read token list tokens status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Read+write token can post but cannot reach admin endpoints.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "rw", "scopes": []string{"read", "write"},
	}, bobSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create rw token: %d %s", rec.Code, rec.Body.String())
	}
	rwToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "hello via token"}, rwToken); rec.Code != http.StatusCreated {
		t.Fatalf("rw token POST post status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil, rwToken); rec.Code != http.StatusOK {
		t.Fatalf("rw token GET timeline status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, rwToken); rec.Code != http.StatusForbidden {
		t.Fatalf("rw token admin overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Even an admin account's write-only token cannot use admin endpoints.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "admin-rw", "scopes": []string{"read", "write"},
	}, adminSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin rw token: %d %s", rec.Code, rec.Body.String())
	}
	adminRW := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, adminRW); rec.Code != http.StatusForbidden {
		t.Fatalf("admin rw token admin overview status=%d", rec.Code)
	}

	// Admin-scope token from admin account reaches admin APIs but still cannot manage tokens.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "admin-full", "scopes": []string{"read", "write", "admin"},
	}, adminSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create admin token: %d %s", rec.Code, rec.Body.String())
	}
	adminToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("admin token admin overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "admin token post"}, adminToken); rec.Code != http.StatusCreated {
		t.Fatalf("admin token post status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "escalate", "scopes": []string{"read", "write", "admin"},
	}, adminToken); rec.Code != http.StatusForbidden {
		t.Fatalf("admin token cannot create tokens: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/2fa", nil, adminToken); rec.Code != http.StatusForbidden {
		t.Fatalf("admin token 2fa status=%d", rec.Code)
	}

	// Legacy token created without scopes keeps full access.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "legacy",
	}, adminSession)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create legacy token: %d %s", rec.Code, rec.Body.String())
	}
	legacyInfo, _ := out["token_info"].(map[string]any)
	if _, hasScopes := legacyInfo["scopes"]; hasScopes {
		t.Fatalf("legacy token should have no scopes: %v", legacyInfo)
	}
	legacyToken := out["token"].(string)
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, legacyToken); rec.Code != http.StatusOK {
		t.Fatalf("legacy token admin overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "legacy token post"}, legacyToken); rec.Code != http.StatusCreated {
		t.Fatalf("legacy token post status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Session token listing exposes scopes and expiry.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/tokens", nil, bobSession)
	if rec.Code != http.StatusOK || out["count"].(float64) < 2 {
		t.Fatalf("list tokens: %d %s", rec.Code, rec.Body.String())
	}
}
