package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/settings"
)

func TestAdminMaintenanceMode(t *testing.T) {
	h, _, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{"maintenance_mode": "false", "maintenance_message": ""}
	srv.SetSettings(settingsStore, defaults, nil)
	reauth := adminReauth(t, h, adminToken)

	// Without step-up confirmation enabling maintenance is refused.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken); rec.Code != http.StatusForbidden || errorCode(t, out) != "reauth_required" {
		t.Fatalf("maintenance without reauth: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{
		"enabled": true, "message": "定期メンテナンス中",
	}, adminToken, reauth)
	if rec.Code != http.StatusOK || out["maintenance_mode"] != true {
		t.Fatalf("enable maintenance: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "hi"}, bobToken)
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "maintenance_mode" {
		t.Errorf("user write in maintenance: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil, bobToken); rec.Code != http.StatusOK {
		t.Errorf("user read in maintenance status=%d, want 200", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "admin ok"}, adminToken); rec.Code != http.StatusCreated {
		t.Errorf("admin write in maintenance status=%d, want 201", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/registration", nil)
	if rec.Code != http.StatusOK || out["maintenance_mode"] != true {
		t.Errorf("registration info maintenance flag = %v", out)
	}
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": false}, adminToken, reauth)
	if rec.Code != http.StatusOK || out["maintenance_mode"] != false {
		t.Fatalf("disable maintenance: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "bob ok"}, bobToken); rec.Code != http.StatusCreated {
		t.Errorf("user write after maintenance status=%d, want 201", rec.Code)
	}
}

func TestAdminSettingsResetExportImport(t *testing.T) {
	h, _, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{
		"edit_window": "", "feeds_allow_private": "false", "s3_secret_key": "",
	}
	srv.SetSettings(settingsStore, defaults, nil)

	rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"edit_window": "12h", "s3_secret_key": "secret-value"},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch settings: status=%d", rec.Code)
	}

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings/export", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: status=%d", rec.Code)
	}
	exportedValues := out["values"].(map[string]any)
	if exportedValues["edit_window"] != "12h" {
		t.Errorf("exported edit_window = %v", exportedValues)
	}
	if _, exists := exportedValues["s3_secret_key"]; exists {
		t.Errorf("export must not include secrets")
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/settings/reset", map[string]any{"keys": []string{"edit_window"}}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := settingsStore.Get("edit_window"); ok {
		t.Errorf("edit_window override still present after reset")
	}
	if _, ok := settingsStore.Get("s3_secret_key"); !ok {
		t.Errorf("unrelated setting removed by partial reset")
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/settings/import", map[string]any{
		"format": "knotia-settings",
		"values": map[string]any{"edit_window": "48h", "s3_secret_key": "should-not-import"},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["imported"].(float64) != 1 || out["skipped_secret"].(float64) != 1 {
		t.Errorf("import counts = %v", out)
	}
	if v, _ := settingsStore.Get("edit_window"); v != "48h" {
		t.Errorf("imported edit_window = %q", v)
	}
	if v, _ := settingsStore.Get("s3_secret_key"); v != "secret-value" {
		t.Errorf("secret was overwritten: %q", v)
	}
}

func TestAdminBackupRestoreAndOrphanCleanup(t *testing.T) {
	h, st, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	srv.SetMediaDir(t.TempDir())
	reauth := adminReauth(t, h, adminToken)

	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, bytes.Repeat([]byte{0}, 64)...)
	up1 := uploadFile(t, h, adminToken, "used.png", png)
	if up1.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", up1.Code, up1.Body.String())
	}
	var m1 map[string]any
	_ = json.Unmarshal(up1.Body.Bytes(), &m1)
	media1ID := m1["media"].(map[string]any)["id"].(string)

	// Insert an orphan media record created 3 hours ago (blob intentionally absent).
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC) // before the test server clock (12:00Z)
	orphan := &model.Media{ID: "orphan-old", AccountID: "acc", ContentType: "image/png", Size: 123, CreatedAt: now}
	if err := st.AddMedia(orphan); err != nil {
		t.Fatalf("add orphan media: %v", err)
	}

	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "with image",
		"attachments": []map[string]any{{"url": "/media/" + media1ID}},
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post with media: status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/media/stats", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("media stats: status=%d", rec.Code)
	}
	if out["count"].(float64) != 2 || out["orphan_count"].(float64) != 1 || out["referenced_count"].(float64) != 1 {
		t.Errorf("media stats = %v", out)
	}

	// Only orphans older than 1 hour are deleted; referenced media is kept.
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/media/cleanup", map[string]any{
		"confirm": true, "older_than_hours": 1,
	}, adminToken, reauth)
	if rec.Code != http.StatusOK || out["deleted"].(float64) != 1 {
		t.Fatalf("cleanup: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := st.GetMedia(orphan.ID); err == nil {
		t.Errorf("orphan metadata still exists")
	}
	if _, err := st.GetMedia(media1ID); err != nil {
		t.Errorf("referenced media was deleted")
	}

	// Backup download then create extra account, then restore.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/backup", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	backupRec := httptest.NewRecorder()
	h.ServeHTTP(backupRec, req)
	if backupRec.Code != http.StatusOK {
		t.Fatalf("backup: status=%d body=%s", backupRec.Code, backupRec.Body.String())
	}
	backupBytes := append([]byte(nil), backupRec.Body.Bytes()...)
	registerAccount(t, h, "bob")

	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/restore", map[string]any{"confirm": "no", "snapshot": json.RawMessage(backupBytes)}, adminToken, reauth); rec.Code != http.StatusBadRequest {
		t.Errorf("restore without confirm status=%d, want 400", rec.Code)
	}
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/restore", map[string]any{"confirm": "RESTORE", "snapshot": json.RawMessage(backupBytes)}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["accounts"].(float64) != 1 {
		t.Errorf("restored accounts = %v, want 1", out["accounts"])
	}
}
