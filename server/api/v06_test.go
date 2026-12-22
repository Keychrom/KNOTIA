package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestModerationReportsAndAudit(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")
	_, carolToken, _ := registerAccount(t, h, "carol")

	_, created := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "spam post #knotia",
	}, bobToken)
	postID := created["post"].(map[string]any)["id"].(string)

	// Carol reports Bob's post.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/reports", map[string]any{
		"target_type": "post", "target_id": postID, "reason": "spam",
	}, carolToken)
	if rec.Code != http.StatusCreated || out["status"] != model.ReportStatusOpen {
		t.Fatalf("create report: status=%d body=%s", rec.Code, rec.Body.String())
	}
	reportID := out["id"].(string)
	// Invalid targets are rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/reports", map[string]any{
		"target_type": "post", "target_id": "urn:knotia:post:missing", "reason": "x",
	}, carolToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("report missing post status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/reports", map[string]any{
		"target_type": "nope", "target_id": postID, "reason": "x",
	}, carolToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("report bad type status=%d", rec.Code)
	}

	// Only admins can list/resolve reports.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/reports", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin reports status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/reports?status=open", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("admin reports: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/reports/"+reportID+"/resolve", map[string]any{
		"action": "resolved", "note": "removed",
	}, adminToken)
	if rec.Code != http.StatusOK || out["status"] != model.ReportStatusResolved {
		t.Fatalf("resolve report: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Admin can remove any post; non-admins cannot use the admin endpoint.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/posts/"+postID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin post delete status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/posts/"+postID, nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("admin post delete status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("deleted post still visible: status=%d", rec.Code)
	}

	// Disabling an account revokes access; cannot disable yourself.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{"disabled": true}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable bob: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("disabled user session status=%d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "account_disabled" {
		t.Errorf("disabled login: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+aliceID, map[string]any{"disabled": true}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("self-disable status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobID, map[string]any{"disabled": false}, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("re-enable bob status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK {
		t.Errorf("re-enabled login status=%d", rec.Code)
	}

	// Audit entries recorded for admin actions.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit: status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries := out["entries"].([]any)
	actions := map[string]bool{}
	for _, raw := range entries {
		actions[raw.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"report.resolved", "post.delete", "user.update"} {
		if !actions[want] {
			t.Errorf("audit missing action %q (have %v)", want, actions)
		}
	}
	_ = st
}

func TestNotificationsGroupingAndSearchAccounts(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	// Seed notifications from different protocols for Bob.
	st.AddNotification(&model.Notification{ID: model.NewID("notif"), AccountID: bobID, Type: model.NotificationFollow, Actor: model.Author{Protocol: model.ProtocolActivityPub, ID: "https://m.example/users/a", Handle: "@a@m.example"}, CreatedAt: now})
	st.AddNotification(&model.Notification{ID: model.NewID("notif"), AccountID: bobID, Type: model.NotificationLike, Actor: model.Author{Protocol: model.ProtocolNostr, ID: "npub1x"}, CreatedAt: now.Add(time.Minute)})
	st.AddNotification(&model.Notification{ID: model.NewID("notif"), AccountID: bobID, Type: model.NotificationReply, Actor: model.AuthorFromAccount(func() *model.Account { a, _ := st.GetAccount(aliceID); return a }()), CreatedAt: now.Add(2 * time.Minute)})

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 3 {
		t.Fatalf("notifications: status=%d body=%s", rec.Code, rec.Body.String())
	}
	groups := out["groups"].(map[string]any)
	for _, proto := range []string{"activitypub", "nostr", "knotia"} {
		g, ok := groups[proto].(map[string]any)
		if !ok || g["total"].(float64) != 1 || g["unread"].(float64) != 1 {
			t.Errorf("group %s = %v", proto, groups[proto])
		}
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications?protocol=nostr", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("protocol filter: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Search returns posts, accounts and tags with filters.
	doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "hello searchable #knotia",
		"tags":    []map[string]any{{"type": "hashtag", "name": "#knotia"}},
	}, adminToken)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/search?q=hello", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("search: status=%d body=%s", rec.Code, rec.Body.String())
	}
	tags := out["tags"].([]any)
	if len(tags) != 1 || tags[0].(map[string]any)["name"] != "#knotia" {
		t.Errorf("search tags = %v", out["tags"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/search?q=ali", nil)
	accounts := out["accounts"].([]any)
	if rec.Code != http.StatusOK || len(accounts) != 1 || accounts[0].(map[string]any)["username"] != "alice" {
		t.Errorf("search accounts = %v (status=%d)", out["accounts"], rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/search?q=hello&scope=local", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("search local scope: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/search?q=hello&scope=bogus", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid search scope status=%d", rec.Code)
	}
}
