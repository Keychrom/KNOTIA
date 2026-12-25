package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPITokenIPAllowlist(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")

	// Validation rejects malformed entries and excessive list sizes.
	tooMany := make([]string, 0, 21)
	for i := 0; i < 21; i++ {
		tooMany = append(tooMany, fmt.Sprintf("198.51.100.%d", i+1))
	}
	badBodies := []map[string]any{
		{"name": "bad-ip", "scopes": []string{"read"}, "allowed_ips": []string{"not-an-ip"}},
		{"name": "bad-cidr", "scopes": []string{"read"}, "allowed_ips": []string{"203.0.113.0/33"}},
		{"name": "too-many", "scopes": []string{"read"}, "allowed_ips": tooMany},
	}
	for i, body := range badBodies {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", body, aliceToken)
		if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Fatalf("invalid allowed_ips body %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// Create with a CIDR and a bare IP; duplicates are removed and de-duped.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name":        "restricted",
		"scopes":      []string{"read"},
		"allowed_ips": []string{"203.0.113.0/24", "198.51.100.7", "203.0.113.0/24"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create restricted token: %d %s", rec.Code, rec.Body.String())
	}
	token := out["token"].(string)
	info := out["token_info"].(map[string]any)
	allowed := info["allowed_ips"].([]any)
	if len(allowed) != 2 || allowed[0] != "203.0.113.0/24" || allowed[1] != "198.51.100.7/32" {
		t.Fatalf("normalized allowed_ips = %v", allowed)
	}
	tokenID := info["id"].(string)

	getNotifications := func(tok, ip string) (*httptest.ResponseRecorder, map[string]any) {
		headers := map[string]string{"Authorization": "Bearer " + tok}
		if ip != "" {
			headers["X-Forwarded-For"] = ip
		}
		return doJSONHeaders(t, h, http.MethodGet, "/api/v1/notifications", nil, headers)
	}
	for _, ip := range []string{"203.0.113.42", "198.51.100.7"} {
		headers := map[string]string{"X-Forwarded-For": ip, "Authorization": "Bearer " + token}
		if rec, _ := doJSONHeaders(t, h, http.MethodGet, "/api/v1/notifications", nil, headers); rec.Code != http.StatusOK {
			t.Fatalf("allowed ip %s status=%d", ip, rec.Code)
		}
	}
	for _, ip := range []string{"203.0.114.1", "198.51.100.8"} {
		rec, out := getNotifications(token, ip)
		if rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
			t.Fatalf("denied ip %s: %d %s", ip, rec.Code, rec.Body.String())
		}
	}
	// Default httptest RemoteAddr (192.0.2.1) is not in the allowlist.
	if rec, out := getNotifications(token, ""); rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
		t.Fatalf("default remote addr: %d %s", rec.Code, rec.Body.String())
	}

	// IPv6 CIDR allowlist.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "v6", "scopes": []string{"read"}, "allowed_ips": []string{"2001:db8::/32"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create v6 token: %d %s", rec.Code, rec.Body.String())
	}
	v6Token := out["token"].(string)
	v6Info := out["token_info"].(map[string]any)
	if v6Info["allowed_ips"].([]any)[0] != "2001:db8::/32" {
		t.Fatalf("v6 allowed_ips = %v", v6Info["allowed_ips"])
	}
	if rec, _ := getNotifications(v6Token, "2001:db8::1"); rec.Code != http.StatusOK {
		t.Fatalf("allowed v6 status=%d", rec.Code)
	}
	if rec, out := getNotifications(v6Token, "2001:db9::1"); rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
		t.Fatalf("denied v6 status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Omitted or empty allowed_ips leaves the token unrestricted.
	for _, body := range []map[string]any{
		{"name": "open", "scopes": []string{"read"}},
		{"name": "empty-list", "scopes": []string{"read"}, "allowed_ips": []string{}},
	} {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", body, aliceToken)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create unrestricted token: %d %s", rec.Code, rec.Body.String())
		}
		openInfo := out["token_info"].(map[string]any)
		if v, ok := openInfo["allowed_ips"]; ok && v != nil {
			if list, _ := v.([]any); len(list) > 0 {
				t.Fatalf("unrestricted token has allowed_ips: %v", v)
			}
		}
		if rec, _ := getNotifications(out["token"].(string), "192.0.2.99"); rec.Code != http.StatusOK {
			t.Fatalf("unrestricted token status=%d", rec.Code)
		}
	}

	// Rotation preserves the allowlist and old token stops working.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+tokenID+"/rotate", nil, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rotate restricted token: %d %s", rec.Code, rec.Body.String())
	}
	rotated := out["token"].(string)
	rotatedInfo := out["token_info"].(map[string]any)
	rotatedAllowed := rotatedInfo["allowed_ips"].([]any)
	if len(rotatedAllowed) != 2 || rotatedAllowed[0] != "203.0.113.0/24" || rotatedAllowed[1] != "198.51.100.7/32" {
		t.Fatalf("rotated allowed_ips = %v", rotatedInfo["allowed_ips"])
	}
	if rec, _ := getNotifications(rotated, "203.0.113.42"); rec.Code != http.StatusOK {
		t.Fatalf("rotated allowed status=%d", rec.Code)
	}
	if rec, out := getNotifications(rotated, "198.51.100.8"); rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
		t.Fatalf("rotated denied status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := getNotifications(token, "203.0.113.42"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token status=%d, want 401", rec.Code)
	}

	// Legacy full-access tokens can still carry an IP allowlist.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "legacy-restricted", "allowed_ips": []string{"198.51.100.7"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create legacy restricted: %d %s", rec.Code, rec.Body.String())
	}
	legacyToken := out["token"].(string)
	legacyInfo := out["token_info"].(map[string]any)
	if _, hasScopes := legacyInfo["scopes"]; hasScopes {
		t.Fatalf("legacy token should have empty scopes: %v", legacyInfo)
	}
	adminHeaders := func(ip string) map[string]string {
		return map[string]string{"X-Forwarded-For": ip, "Authorization": "Bearer " + legacyToken}
	}
	if rec, _ := doJSONHeaders(t, h, http.MethodGet, "/api/v1/admin/overview", nil, adminHeaders("198.51.100.7")); rec.Code != http.StatusOK {
		t.Fatalf("legacy allowed admin status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSONHeaders(t, h, http.MethodGet, "/api/v1/admin/overview", nil, adminHeaders("203.0.113.1")); rec.Code != http.StatusForbidden || errorCode(t, out) != "token_ip_not_allowed" {
		t.Fatalf("legacy denied admin status=%d body=%s", rec.Code, rec.Body.String())
	}
}
