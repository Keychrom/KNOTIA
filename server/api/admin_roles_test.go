package api_test

import (
	"net/http"
	"testing"

	"github.com/knotia-project/knotia/server/settings"
)

func TestAdminScopedRoles(t *testing.T) {
	h, _, srv := newTestServer(t)
	adminID, adminToken, _ := registerAccount(t, h, "alice")
	modID, modToken, _ := registerAccount(t, h, "mod")
	opID, opToken, _ := registerAccount(t, h, "op")
	userID, _, _ := registerAccount(t, h, "bob")
	_, carolToken, _ := registerAccount(t, h, "carol")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(settingsStore, map[string]string{
		"maintenance_mode": "false", "admin_reauth_required": "true", "edit_window": "",
	}, nil)

	// Only a full admin can change roles.
	rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+modID, map[string]any{"role": "moderator"}, adminToken)
	if rec.Code != http.StatusOK || out["role"] != "moderator" {
		t.Fatalf("promote moderator: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+opID, map[string]any{"role": "operator"}, adminToken)
	if rec.Code != http.StatusOK || out["role"] != "operator" {
		t.Fatalf("promote operator: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Invalid role and self-role-change are rejected.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+userID, map[string]any{"role": "superuser"}, adminToken); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid role status=%d, want 400", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+adminID, map[string]any{"role": "moderator"}, adminToken); rec.Code != http.StatusConflict {
		t.Errorf("demote last full admin status=%d, want 409", rec.Code)
	}

	// Account views expose the concrete admin scopes for the signed-in role.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, modToken)
	if rec.Code != http.StatusOK || out["role"] != "moderator" {
		t.Fatalf("moderator me: status=%d body=%s", rec.Code, rec.Body.String())
	}
	scopes := out["admin_scopes"].([]any)
	hasScope := func(list []any, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}
	if !hasScope(scopes, "reports") || hasScope(scopes, "settings.write") {
		t.Errorf("moderator scopes = %v", scopes)
	}
	_, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, opToken)
	if out["role"] != "operator" {
		t.Errorf("operator me role = %v", out["role"])
	}

	// ---- Moderator: reports, feedback, users (suspend/revoke), audit ----
	for _, path := range []string{
		"/api/v1/admin/overview", "/api/v1/admin/users", "/api/v1/admin/reports",
		"/api/v1/admin/feedback", "/api/v1/admin/audit",
	} {
		if rec, _ := doJSON(t, h, http.MethodGet, path, nil, modToken); rec.Code != http.StatusOK {
			t.Errorf("moderator GET %s status=%d, want 200", path, rec.Code)
		}
	}
	// Moderator can edit notes and revoke credentials of normal users.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+userID, map[string]any{"admin_note": "mod note"}, modToken); rec.Code != http.StatusOK {
		t.Errorf("moderator note status=%d, want 200: %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+userID+"/revoke-sessions", nil, modToken); rec.Code != http.StatusOK {
		t.Errorf("moderator revoke sessions status=%d, want 200", rec.Code)
	}
	// Moderator can resolve reports and delete reported posts.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "moderated post"}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/admin/posts/"+postID, nil, modToken); rec.Code != http.StatusNoContent {
		t.Errorf("moderator delete post status=%d, want 204: %s", rec.Code, rec.Body.String())
	}

	// Moderator cannot change roles, reset passwords, touch settings or plugins,
	// access deliveries, or modify a full admin account.
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, "/api/v1/admin/users/" + userID, map[string]any{"role": "admin"}},
		{http.MethodPost, "/api/v1/admin/users/" + userID + "/password-reset", nil},
		{http.MethodPost, "/api/v1/admin/users/" + adminID + "/revoke-sessions", nil},
		{http.MethodPatch, "/api/v1/admin/users/" + adminID, map[string]any{"admin_note": "nope"}},
		{http.MethodGet, "/api/v1/admin/settings", nil},
		{http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"edit_window": "1h"}}},
		{http.MethodGet, "/api/v1/admin/plugins", nil},
		{http.MethodGet, "/api/v1/admin/deliveries", nil},
		{http.MethodGet, "/api/v1/admin/registration", nil},
		{http.MethodGet, "/api/v1/admin/relays", nil},
		{http.MethodGet, "/api/v1/admin/announcements", nil},
		{http.MethodGet, "/api/v1/admin/backup", nil},
	} {
		rec, out := doJSON(t, h, tc.method, tc.path, tc.body, modToken)
		if rec.Code != http.StatusForbidden || errorCode(t, out) != "insufficient_scope" {
			t.Errorf("moderator %s %s: status=%d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// ---- Operator: settings, federation/relays, deliveries, registration,
	// announcements, read-only users and audit ----
	for _, path := range []string{
		"/api/v1/admin/overview", "/api/v1/admin/users", "/api/v1/admin/settings",
		"/api/v1/admin/plugins", "/api/v1/admin/deliveries", "/api/v1/admin/registration",
		"/api/v1/admin/relays", "/api/v1/admin/federation", "/api/v1/admin/announcements",
		"/api/v1/admin/audit", "/api/v1/admin/media/stats",
	} {
		if rec, _ := doJSON(t, h, http.MethodGet, path, nil, opToken); rec.Code != http.StatusOK {
			t.Errorf("operator GET %s status=%d, want 200: %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"edit_window": "12h"}}, opToken); rec.Code != http.StatusOK {
		t.Errorf("operator patch settings status=%d body=%s", rec.Code, rec.Body.String())
	} else if out["values"].(map[string]any)["edit_window"] != "12h" {
		t.Errorf("operator edit_window = %v", out["values"])
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{"title": "op news", "body": "from operator"}, opToken); rec.Code != http.StatusCreated {
		t.Errorf("operator create announcement status=%d, want 201: %s", rec.Code, rec.Body.String())
	}

	// Operator cannot moderate, manage users, or run full-admin danger actions.
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/admin/reports", nil},
		{http.MethodGet, "/api/v1/admin/feedback", nil},
		{http.MethodPatch, "/api/v1/admin/users/" + userID, map[string]any{"admin_note": "nope"}},
		{http.MethodPost, "/api/v1/admin/users/" + userID + "/revoke-sessions", nil},
		{http.MethodPost, "/api/v1/admin/users/" + userID + "/anonymize", map[string]any{"confirm": "bob"}},
		{http.MethodGet, "/api/v1/admin/backup", nil},
		{http.MethodPost, "/api/v1/admin/restore", map[string]any{"confirm": "RESTORE"}},
		{http.MethodPost, "/api/v1/admin/knp/rotate-key", map[string]any{}},
	} {
		rec, out := doJSON(t, h, tc.method, tc.path, tc.body, opToken)
		if rec.Code != http.StatusForbidden || errorCode(t, out) != "insufficient_scope" {
			t.Errorf("operator %s %s: status=%d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Regular users still cannot enter the admin API.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, carolToken); rec.Code != http.StatusForbidden {
		t.Errorf("user overview status=%d, want 403", rec.Code)
	}

	// Scoped admins bypass maintenance mode and can keep working while it is on.
	reauth := adminReauth(t, h, adminToken)
	rec, _ = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable maintenance: %d %s", rec.Code, rec.Body.String())
	}
	// Re-login the scoped admins (sessions are unaffected by maintenance).
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "moderator post during maintenance"}, modToken); rec.Code != http.StatusCreated {
		t.Errorf("moderator write during maintenance status=%d, want 201: %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, opToken); rec.Code != http.StatusOK {
		t.Errorf("operator admin read during maintenance status=%d, want 200", rec.Code)
	}
	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": false}, adminToken, reauth); rec.Code != http.StatusOK {
		t.Fatalf("disable maintenance: %d", rec.Code)
	}

	// Demoting back to user removes admin access immediately.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+modID, map[string]any{"role": "user"}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("demote moderator: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, modToken); rec.Code != http.StatusForbidden {
		t.Errorf("demoted user overview status=%d, want 403", rec.Code)
	}
	// The last full admin cannot be demoted.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+adminID, map[string]any{"role": "user"}, adminToken); rec.Code == http.StatusOK {
		t.Errorf("self demote should fail: %s", rec.Body.String())
	} else {
		_ = out
	}
}
