package api_test

import (
	"net/http"
	"testing"
)

func TestAdminConsoleAPIs(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Non-admins are forbidden.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, bobToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Fatalf("non-admin overview: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/users", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin users status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous admin status=%d, want 401", rec.Code)
	}

	// Overview for the admin.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["accounts"].(float64) != 2 || out["federation"].(map[string]any)["mode"] != "open" {
		t.Errorf("overview = %v", out)
	}
	if _, ok := out["reports_open"]; !ok {
		t.Errorf("overview missing reports_open: %v", out)
	}

	// Users list includes stats and roles.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/users", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("users status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Demoting the last admin is refused.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+aliceID, map[string]any{"role": "user"}, adminToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "conflict" {
		t.Errorf("demote last admin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Promote Bob, then Alice can be demoted.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{"role": "admin"}, adminToken)
	if rec.Code != http.StatusOK || out["role"] != "admin" {
		t.Fatalf("promote bob: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+aliceID, map[string]any{"role": "user"}, adminToken)
	if rec.Code != http.StatusOK || out["role"] != "user" {
		t.Errorf("demote alice: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Federation policy update (Bob is now the remaining admin).
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/federation", nil, bobToken)
	if rec.Code != http.StatusOK || out["mode"] != "open" {
		t.Fatalf("federation get: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/admin/federation", map[string]any{
		"mode": "allowlist", "blocked": []string{"evil.example", "https://Bad.Example/"}, "allowed": []string{"friend.example"},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("federation put: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["mode"] != "allowlist" {
		t.Errorf("policy mode = %v", out["mode"])
	}
	blocked, _ := out["blocked"].([]any)
	if len(blocked) != 2 || blocked[0] != "bad.example" || blocked[1] != "evil.example" {
		t.Errorf("blocked = %v", out["blocked"])
	}
	if st.IsInstanceAllowed("evil.example") || st.IsInstanceAllowed("random.example") || !st.IsInstanceAllowed("friend.example") {
		t.Errorf("federation policy not enforced by store")
	}
	// Invalid domain is rejected.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/admin/federation", map[string]any{
		"mode": "open", "blocked": []string{"bad/domain"}, "allowed": []string{},
	}, bobToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid federation domain: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Deliveries listing for admins (with dead_letter filter).
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries?dead_letter=1", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("admin deliveries: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
