package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/plugins"
	"github.com/knotia-project/knotia/server/store"
)

func TestAdminPluginManagement(t *testing.T) {
	pluginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"display_name": "Managed Plugin", "supports": map[string]string{"publish": "full"}, "visibilities": []string{"public"},
			})
		case "/verify_proof":
			_ = json.NewEncoder(w).Encode(map[string]any{"verified": false})
		default:
			http.NotFound(w, r)
		}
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
	pluginPath := filepath.Join(t.TempDir(), "plugins.json")
	mgr := plugins.NewManager(reg, pluginPath, []model.Protocol{model.ProtocolActivityPub}, logger)
	srv.SetPluginManager(mgr)
	h := srv.Handler()
	_, adminToken, _ := registerAccount(t, h, "admin") // first account is admin
	_, userToken, _ := registerAccount(t, h, "user")

	// Auth/role checks.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/plugins", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/plugins", nil, userToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin list status=%d, want 403", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/plugins", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 || out["path"] != pluginPath {
		t.Fatalf("initial list: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Save a plugin and verify live registry + masked token response.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{{
			"protocol": "custom", "display_name": "Managed Plugin",
			"base_url": pluginServer.URL, "token": "top-secret", "timeout_seconds": 12, "allow_private_network": true,
		}},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("save plugins: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, leaked := out["plugins"].([]any)[0].(map[string]any)["token"]; leaked {
		t.Errorf("plugin token leaked in response: %s", rec.Body.String())
	}
	entry := out["plugins"].([]any)[0].(map[string]any)
	if entry["protocol"] != "custom" || entry["token_set"] != true || entry["allow_private_network"] != true {
		t.Errorf("saved plugin view = %v", entry)
	}
	if status, ok := entry["status"].(map[string]any); !ok || status["state"] != "healthy" || status["max_requests_per_minute"].(float64) != 120 {
		t.Errorf("saved plugin sandbox status = %v", entry["status"])
	}
	if _, ok := reg.Get(model.Protocol("custom")); !ok {
		t.Errorf("plugin adapter not registered live")
	}
	// Capabilities endpoint immediately reflects the new plugin.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities status=%d", rec.Code)
	}
	raw, _ := json.Marshal(out)
	if !stringsContains(string(raw), `"protocol":"custom"`) {
		t.Errorf("capabilities missing dynamic plugin: %s", raw)
	}
	// Plugin sandbox status records the capability request; reset endpoint is admin-only.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/plugins", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list plugins after capability fetch: %d", rec.Code)
	}
	status := out["plugins"].([]any)[0].(map[string]any)["status"].(map[string]any)
	if status["requests"].(float64) < 1 {
		t.Errorf("plugin sandbox requests = %v, want >=1", status["requests"])
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/reset", nil, userToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin plugin reset status=%d, want 403", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/custom/reset", nil, adminToken)
	if rec.Code != http.StatusOK || out["reset"] != true || out["status"].(map[string]any)["state"] != "healthy" {
		t.Errorf("plugin reset response: %d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/missing/reset", nil, adminToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing plugin reset status=%d, want 404", rec.Code)
	}

	// Updating without token preserves the stored token; clear_token removes it.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{{"protocol": "custom", "base_url": pluginServer.URL, "allow_private_network": true}},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update without token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := mgr.Configs(); len(got) != 1 || got[0].Token != "top-secret" {
		t.Errorf("token should be preserved, configs = %+v", got)
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{{"protocol": "custom", "base_url": pluginServer.URL, "clear_token": true, "allow_private_network": true}},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := mgr.Configs(); len(got) != 1 || got[0].Token != "" {
		t.Errorf("token should be cleared, configs = %+v", got)
	}

	// Invalid config is rejected and live plugin stays registered.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{{"protocol": "custom", "base_url": "ftp://bad"}},
	}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid base_url status=%d, want 400", rec.Code)
	}
	if _, ok := reg.Get(model.Protocol("custom")); !ok {
		t.Errorf("invalid save should not unregister current plugin")
	}
	// Removing all plugins unregisters the adapter live.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{"plugins": []any{}}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove plugins: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := reg.Get(model.Protocol("custom")); ok {
		t.Errorf("plugin adapter should be removed")
	}
}

func stringsContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
