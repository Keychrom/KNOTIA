package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/plugins"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

func TestAnnouncementSchedulingAndDrafts(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	future := now.Add(48 * time.Hour).Format(time.RFC3339)
	past := now.Add(-time.Hour).Format(time.RFC3339)

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "予約のお知らせ", "body": "明日公開", "active": true, "publish_at": future,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create scheduled: status=%d body=%s", rec.Code, rec.Body.String())
	}
	ann := out["announcement"].(map[string]any)
	id := ann["id"].(string)
	if ann["publish_at"] == nil {
		t.Errorf("scheduled announcement missing publish_at: %v", ann)
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil, userToken); rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("scheduled announcement must not be visible yet: %d %s", rec.Code, rec.Body.String())
	}

	// Drafts are never visible even when publish_at is in the past.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "下書き", "body": "まだ非公開", "active": false, "publish_at": past,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create draft: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil, userToken); out["count"].(float64) != 0 {
		t.Errorf("draft announcement visible: %s", rec.Body.String())
	}

	// Moving publish_at to the past publishes the scheduled announcement.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/announcements/"+id, map[string]any{
		"publish_at": past,
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update publish_at: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/announcements", nil, userToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("published announcement count = %v", out)
	}
	if out["announcements"].([]any)[0].(map[string]any)["title"] != "予約のお知らせ" {
		t.Errorf("wrong announcement visible: %v", out)
	}

	// expires_at must be after publish_at.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/announcements/"+id, map[string]any{
		"publish_at": future, "expires_at": now.Add(24 * time.Hour).Format(time.RFC3339),
	}, adminToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("expiry before publish status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Admin listing exposes server time and both announcements.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/announcements", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 || out["now"] == nil {
		t.Errorf("admin list: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuditSearchAndCSVExport(t *testing.T) {
	h, st, _ := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")
	doJSON(t, h, http.MethodPost, "/api/v1/admin/announcements", map[string]any{
		"title": "監査テスト", "body": "本文", "active": true,
	}, adminToken)
	st.AppendAudit(model.AuditEntry{
		ID: "audit-special", ActorID: "acc-x", ActorHandle: "@x@example",
		Action: "test.special", TargetType: "instance", TargetID: "i1",
		Detail: "=HYPERLINK(\"http://evil\")", CreatedAt: time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC),
	})

	// Action prefix + actor filter.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?action=announcement&actor=alice", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit filter: status=%d", rec.Code)
	}
	for _, raw := range out["entries"].([]any) {
		e := raw.(map[string]any)
		if !strings.HasPrefix(e["action"].(string), "announcement") {
			t.Errorf("filtered entry has action %v", e["action"])
		}
		if !strings.Contains(strings.ToLower(e["actor_handle"].(string)), "alice") {
			t.Errorf("filtered entry has actor %v", e["actor_handle"])
		}
	}
	if len(out["entries"].([]any)) == 0 {
		t.Errorf("expected announcement audit entries")
	}
	actions := out["actions"].([]any)
	foundAction := false
	for _, a := range actions {
		if a == "test.special" {
			foundAction = true
		}
	}
	if !foundAction {
		t.Errorf("actions missing test.special: %v", actions)
	}

	// Query matches detail text.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?q=special", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("query filter: %d %s", rec.Code, rec.Body.String())
	}

	// Date filter and validation.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?from=2026-12-23", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("from filter: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?from=2026-12-23&to=2026-12-22", nil, adminToken); rec.Code != http.StatusBadRequest {
		t.Errorf("reversed range status=%d, want 400", rec.Code)
	}

	// CSV export with BOM, headers, formula neutralisation and audit trail.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit?format=csv&q=special", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	csvRec := httptest.NewRecorder()
	h.ServeHTTP(csvRec, req)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("csv export: status=%d body=%s", csvRec.Code, csvRec.Body.String())
	}
	if ct := csvRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("csv content-type = %q", ct)
	}
	if cd := csvRec.Header().Get("Content-Disposition"); !strings.Contains(cd, "knotia-audit-") || !strings.Contains(cd, ".csv") {
		t.Errorf("csv content-disposition = %q", cd)
	}
	body := csvRec.Body.Bytes()
	if len(body) < 3 || body[0] != 0xef || body[1] != 0xbb || body[2] != 0xbf {
		t.Errorf("csv missing UTF-8 BOM")
	}
	text := string(body)
	if !strings.Contains(text, "created_at,actor_id,actor_handle,action,target_type,target_id,detail,id") {
		t.Errorf("csv header missing: %s", text)
	}
	if !strings.Contains(text, "test.special") || !strings.Contains(text, "'=HYPERLINK") {
		t.Errorf("csv row missing/unsanitised: %s", text)
	}
	// Export itself is audited.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?action=audit.export", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) < 1 {
		t.Errorf("audit export not recorded: %s", rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?format=csv", nil, userToken); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin csv status=%d, want 403", rec.Code)
	}
}

func TestAdminReauthStepUp(t *testing.T) {
	h, _, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(settingsStore, map[string]string{"maintenance_mode": "false", "admin_reauth_required": "true"}, nil)

	// Wrong password is rejected.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/reauth", map[string]any{"password": "wrong"}, adminToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "invalid_credentials" {
		t.Errorf("wrong password: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Non-admins cannot request step-up tokens.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/reauth", map[string]any{"password": testPassword}, userToken); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin reauth status=%d, want 403", rec.Code)
	}
	// Sensitive endpoint without token.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "reauth_required" {
		t.Errorf("maintenance without reauth: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Invalid token is rejected.
	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken, "bogus"); rec.Code != http.StatusForbidden {
		t.Errorf("bogus token status=%d, want 403", rec.Code)
	}
	reauth := adminReauth(t, h, adminToken)
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("maintenance with reauth: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": false}, adminToken, reauth); rec.Code != http.StatusOK {
		t.Fatalf("maintenance disable with reauth failed: %d", rec.Code)
	}

	// Disabling the setting removes the step-up requirement.
	if err := settingsStore.Replace(map[string]string{"admin_reauth_required": "false"}); err != nil {
		t.Fatalf("replace settings: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/maintenance", map[string]any{"enabled": true}, adminToken)
	if rec.Code != http.StatusOK {
		t.Errorf("maintenance with reauth disabled: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Successful reauth is audited.
	_, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?action=admin.reauth", nil, adminToken)
	if out["count"].(float64) < 1 {
		t.Errorf("admin.reauth not audited: %v", out)
	}
}

func TestAdminPluginConnectivityTest(t *testing.T) {
	var failCapabilities atomic.Bool
	pluginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/capabilities" {
			http.NotFound(w, r)
			return
		}
		if failCapabilities.Load() {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"display_name": "Probe Plugin",
			"supports":     map[string]string{"publish": "full", "fetch_post": "partial", "delete": "unsupported"},
		})
	}))
	defer pluginServer.Close()

	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(activitypub.New())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	mgr := plugins.NewManager(reg, filepath.Join(t.TempDir(), "plugins.json"), []model.Protocol{model.ProtocolActivityPub}, logger)
	srv.SetPluginManager(mgr)
	h := srv.Handler()
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")

	// Not configured -> 404.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/test", nil, adminToken); rec.Code != http.StatusNotFound {
		t.Errorf("unknown plugin test status=%d, want 404", rec.Code)
	}
	rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{{
			"protocol": "custom", "base_url": pluginServer.URL,
			"timeout_seconds": 5, "allow_private_network": true,
			"allowed_capabilities": []string{"publish", "fetch_post"},
		}},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("save plugin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/test", nil, userToken); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin plugin test status=%d, want 403", rec.Code)
	}
	// Capabilities were already cached by the save/list flow; the test must
	// still perform a live request. Reset first to start from a clean counter.
	doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/reset", nil, adminToken)
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/test", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok"] != true {
		t.Fatalf("plugin test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	result := out["result"].(map[string]any)
	if result["display_name"] != "Probe Plugin" {
		t.Errorf("result display_name = %v", result["display_name"])
	}
	capsList := result["capabilities"].([]any)
	if len(capsList) != 2 || capsList[0] != "fetch_post:partial" || capsList[1] != "publish:full" {
		t.Errorf("result capabilities = %v", capsList)
	}
	status := out["status"].(map[string]any)
	if status["requests"].(float64) < 1 || status["state"] != "healthy" {
		t.Errorf("plugin status after test = %v", status)
	}

	// Connectivity failure is reported as ok=false with the error message.
	failCapabilities.Store(true)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/test", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok"] != false {
		t.Fatalf("failing plugin test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	failed := out["result"].(map[string]any)
	if msg, _ := failed["error"].(string); !strings.Contains(msg, "502") {
		t.Errorf("failing test error = %v", failed["error"])
	}
}
