package api_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestFeedbackCornerAndAdminManagement(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice") // first account = admin
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	_ = aliceID

	// Auth required for the feedback corner.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/feedback", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated feedback list status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feedback", map[string]any{"message": "hi"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated feedback submit status=%d, want 401", rec.Code)
	}

	// Bob submits feedback.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/feedback", map[string]any{
		"category": "bug", "subject": "Crash on home", "message": "The app crashes when I open home.",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create feedback: status=%d body=%s", rec.Code, rec.Body.String())
	}
	fb := out["feedback"].(map[string]any)
	fbID := fb["id"].(string)
	if fb["status"] != "open" || fb["category"] != "bug" || fb["account_id"] != bobID {
		t.Errorf("feedback = %v", fb)
	}
	// Validation.
	for i, body := range []map[string]any{
		{"category": "bogus", "message": "x"},
		{"message": "   "},
		{"subject": "a", "message": "x", "category": "invalid"},
	} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feedback", body, bobToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad feedback #%d status=%d, want 400", i, rec.Code)
		}
	}
	long := make([]byte, 2001)
	for i := range long {
		long[i] = 'a'
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feedback", map[string]any{"category": "other", "message": string(long)}, bobToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("too long feedback message status=%d, want 400", rec.Code)
	}

	// Users only see their own feedback.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feedback", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("bob feedback list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feedback", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("alice own feedback list should be empty: %s", rec.Body.String())
	}

	// Admin console endpoints are admin-only.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/feedback", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin feedback list status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/feedback/"+fbID, map[string]any{"status": "resolved"}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin feedback update status=%d, want 403", rec.Code)
	}

	// Admin sees all feedback with reporter details.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/feedback", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["open_count"].(float64) != 1 {
		t.Fatalf("admin feedback list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	item := out["feedback"].([]any)[0].(map[string]any)
	reporter := item["reporter"].(map[string]any)
	if reporter["handle"] != bobAcc["handle"] || reporter["display_name"] != bobAcc["display_name"] {
		t.Errorf("reporter = %v", reporter)
	}
	// Invalid filters are rejected.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/feedback?status=bogus", nil, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad feedback filter status=%d, want 400", rec.Code)
	}

	// Admin updates status + reply; submitter gets a notification and audit entry.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/feedback/"+fbID, map[string]any{
		"status": "in_progress", "admin_reply": "Thanks! We are looking into it.",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update feedback: status=%d body=%s", rec.Code, rec.Body.String())
	}
	updated := out["feedback"].(map[string]any)
	if updated["status"] != "in_progress" || updated["admin_reply"] != "Thanks! We are looking into it." || updated["admin_id"] != aliceID {
		t.Errorf("updated feedback = %v", updated)
	}
	// Validation on update.
	for _, body := range []map[string]any{{}, {"status": "unknown"}} {
		rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/feedback/"+fbID, body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad feedback update %v status=%d, want 400", body, rec.Code)
		}
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/feedback/missing", map[string]any{"status": "resolved"}, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing feedback update status=%d, want 404", rec.Code)
	}
	// Audit log contains the update.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?limit=20", nil, aliceToken)
	if !containsAny(mustJSON(out["entries"]), "feedback.update", fbID) {
		t.Errorf("audit log missing feedback.update: %s", rec.Body.String())
	}
	// Bob has a feedback_update notification and can mark it read individually.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob notifications: status=%d", rec.Code)
	}
	notifs := out["notifications"].([]any)
	if len(notifs) != 1 {
		t.Fatalf("bob notifications = %v", notifs)
	}
	n := notifs[0].(map[string]any)
	if n["type"] != "feedback_update" || n["feedback_id"] != fbID || n["read"] != false {
		t.Errorf("feedback notification = %v", n)
	}
	nid := n["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/notifications/"+nid+"/read", nil, bobToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("mark one notification read status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, bobToken)
	if out["notifications"].([]any)[0].(map[string]any)["read"] != true {
		t.Errorf("notification not read: %s", rec.Body.String())
	}
	// Another account cannot mark Bob's notification read.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/notifications/"+nid+"/read", nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign notification read status=%d, want 404", rec.Code)
	}
	// Bob's own feedback list shows the reply.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feedback", nil, bobToken)
	own := out["feedback"].([]any)[0].(map[string]any)
	if own["admin_reply"] != "Thanks! We are looking into it." || own["status"] != "in_progress" {
		t.Errorf("bob own feedback = %v", own)
	}
	// Admin overview reports open feedback count.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", nil, aliceToken)
	if rec.Code != http.StatusOK || out["feedback_open"].(float64) != 0 {
		t.Errorf("admin overview feedback_open = %v", out["feedback_open"])
	}

	// Persistence round-trip.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	if got := reloaded.ListAllFeedback(); len(got) != 1 || got[0].AdminReply == "" || got[0].Status != "in_progress" {
		t.Errorf("reloaded feedback = %+v", got)
	}
}

func TestAnnouncements(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice") // admin
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Auth and admin guards.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated announcements status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/announcements", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin announcements status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{"title": "x", "body": "y"}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin announcement create status=%d, want 403", rec.Code)
	}

	// Create active announcement.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "Maintenance", "body": "We will restart at 23:00.",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create announcement: status=%d body=%s", rec.Code, rec.Body.String())
	}
	a := out["announcement"].(map[string]any)
	aID := a["id"].(string)
	if a["active"] != true || a["title"] != "Maintenance" {
		t.Errorf("announcement = %v", a)
	}
	// Create expired and inactive announcements (not shown to users).
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "Old", "body": "expired", "expires_at": "2020-01-01T00:00:00Z",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create expired announcement status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "Draft", "body": "inactive", "active": false,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create inactive announcement status=%d", rec.Code)
	}
	// Validation.
	for i, body := range []map[string]any{
		{"title": "", "body": "x"},
		{"title": "x", "body": ""},
		{"title": "x", "body": "y", "expires_at": "not-a-date"},
	} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad announcement #%d status=%d, want 400", i, rec.Code)
		}
	}

	// Users see only the active, non-expired announcement.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["announcements"].([]any)[0].(map[string]any)["id"] != aID {
		t.Errorf("active announcements: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Admin sees all.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/announcements", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Errorf("admin announcements: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Update title, deactivate, then reactivate and clear expiry.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/announcements/"+aID, map[string]any{
		"title": "Maintenance updated", "active": false,
	}, aliceToken)
	if rec.Code != http.StatusOK || out["announcement"].(map[string]any)["active"] != false {
		t.Fatalf("update announcement: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil, bobToken)
	if out["count"].(float64) != 0 {
		t.Errorf("inactive announcement still visible: %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/announcements/"+aID, map[string]any{
		"active": true, "expires_at": "",
	}, aliceToken)
	if rec.Code != http.StatusOK || out["announcement"].(map[string]any)["title"] != "Maintenance updated" {
		t.Errorf("reactivate announcement: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, body := range []map[string]any{{}, {"expires_at": "bad"}} {
		rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/announcements/"+aID, body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad announcement patch %v status=%d, want 400", body, rec.Code)
		}
	}
	// Persistence.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	if got := reloaded.ListAnnouncements(); len(got) != 3 {
		t.Errorf("reloaded announcements = %d", len(got))
	}
	// Delete.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/announcements/"+aID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete announcement status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/announcements/"+aID, nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("second delete announcement status=%d, want 404", rec.Code)
	}
}
