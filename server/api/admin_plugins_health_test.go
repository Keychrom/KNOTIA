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
	"github.com/knotia-project/knotia/server/store"
)

func TestAdminPluginHealthAndBulkTest(t *testing.T) {
	var failB atomic.Bool
	pluginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/a/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"display_name": "Plugin A", "supports": map[string]string{"publish": "full"},
			})
		case "/b/capabilities":
			if failB.Load() {
				http.Error(w, "upstream down", http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"display_name": "Plugin B", "supports": map[string]string{"fetch_post": "partial"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer pluginServer.Close()

	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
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

	rec, out := doJSON(t, h, http.MethodPut, "/api/v1/admin/plugins", map[string]any{
		"plugins": []map[string]any{
			{"protocol": "alpha", "display_name": "Alpha", "base_url": pluginServer.URL + "/a", "allow_private_network": true, "timeout_seconds": 5},
			{"protocol": "beta", "display_name": "Beta", "base_url": pluginServer.URL + "/b", "allow_private_network": true, "timeout_seconds": 5},
		},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("save plugins: status=%d body=%s", rec.Code, rec.Body.String())
	}
	summary := out["summary"].(map[string]any)
	if summary["total"].(float64) != 2 || summary["healthy"].(float64) != 2 || summary["requests"].(float64) != 0 {
		t.Errorf("initial summary = %v", summary)
	}

	// Healthy probe records success latency and keeps error history empty.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/alpha/test", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok"] != true {
		t.Fatalf("alpha test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	alphaStatus := out["status"].(map[string]any)
	if alphaStatus["requests"].(float64) != 1 || alphaStatus["state"] != "healthy" {
		t.Errorf("alpha status = %v", alphaStatus)
	}
	if _, exists := alphaStatus["last_latency_ms"]; !exists {
		t.Errorf("alpha status missing last_latency_ms: %v", alphaStatus)
	}
	if alphaStatus["last_success_at"] == nil {
		t.Errorf("alpha status missing last_success_at: %v", alphaStatus)
	}
	if _, exists := alphaStatus["recent_errors"]; exists {
		t.Errorf("healthy plugin should have no recent_errors: %v", alphaStatus)
	}

	// Failing probe records error history, failure timestamp and degraded state.
	failB.Store(true)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/beta/test", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok"] != false {
		t.Fatalf("beta failing test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	betaStatus := out["status"].(map[string]any)
	if betaStatus["state"] != "degraded" || betaStatus["failures"].(float64) != 1 || betaStatus["consecutive_failures"].(float64) != 1 {
		t.Errorf("beta status = %v", betaStatus)
	}
	if betaStatus["last_failure_at"] == nil {
		t.Errorf("beta missing last_failure_at: %v", betaStatus)
	}
	if msg, _ := betaStatus["last_error"].(string); !strings.Contains(msg, "502") {
		t.Errorf("beta last_error = %v", betaStatus["last_error"])
	}
	recent := betaStatus["recent_errors"].([]any)
	if len(recent) != 1 {
		t.Fatalf("beta recent_errors = %v", recent)
	}
	firstErr := recent[0].(map[string]any)
	if firstErr["op"] != "capabilities" || !strings.Contains(firstErr["message"].(string), "502") || firstErr["at"] == nil {
		t.Errorf("beta recent error entry = %v", firstErr)
	}

	// List response includes aggregate health summary.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/plugins", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list plugins: %d", rec.Code)
	}
	summary = out["summary"].(map[string]any)
	if summary["total"].(float64) != 2 || summary["healthy"].(float64) != 1 || summary["degraded"].(float64) != 1 ||
		summary["requests"].(float64) != 2 || summary["failures"].(float64) != 1 || summary["successful"].(float64) != 1 {
		t.Errorf("summary after one failure = %v", summary)
	}

	// A failing plugin must not break the public capability matrix used by
	// the web client at startup.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities with failing plugin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rawCapabilities, _ := json.Marshal(out)
	if !strings.Contains(string(rawCapabilities), `"protocol":"alpha"`) {
		t.Errorf("capabilities should still include healthy plugin: %s", rawCapabilities)
	}
	if strings.Contains(string(rawCapabilities), `"protocol":"beta"`) {
		t.Errorf("capabilities should skip failing plugin: %s", rawCapabilities)
	}

	// Batch test requires admin.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/test-all", nil, userToken); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin test-all status=%d, want 403", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/test-all", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated test-all status=%d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/test-all", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 || out["ok_count"].(float64) != 1 || out["failed_count"].(float64) != 1 {
		t.Fatalf("test-all: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["tested_at"] == nil {
		t.Errorf("test-all missing tested_at")
	}
	for _, raw := range out["results"].([]any) {
		item := raw.(map[string]any)
		switch item["protocol"] {
		case "alpha":
			if item["ok"] != true || item["display_name"] != "Plugin A" {
				t.Errorf("alpha outcome = %v", item)
			}
			capsList := item["capabilities"].([]any)
			if len(capsList) != 1 || capsList[0] != "publish:full" {
				t.Errorf("alpha capabilities = %v", capsList)
			}
		case "beta":
			if item["ok"] != false || !strings.Contains(item["error"].(string), "502") {
				t.Errorf("beta outcome = %v", item)
			}
			if len(item["status"].(map[string]any)["recent_errors"].([]any)) < 2 {
				t.Errorf("beta should keep at least two recent errors: %v", item["status"])
			}
		default:
			t.Errorf("unexpected outcome protocol %v", item["protocol"])
		}
	}

	// Recovery: after the upstream is fixed, a batch test succeeds while the
	// recent error history remains available for diagnostics.
	failB.Store(false)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/test-all", nil, adminToken)
	if rec.Code != http.StatusOK || out["ok_count"].(float64) != 2 || out["failed_count"].(float64) != 0 {
		t.Fatalf("recovered test-all: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, raw := range out["results"].([]any) {
		item := raw.(map[string]any)
		if item["protocol"] == "beta" {
			betaStatus = item["status"].(map[string]any)
			if betaStatus["state"] != "healthy" || betaStatus["last_error"] != nil && betaStatus["last_error"] != "" {
				t.Errorf("beta should recover to healthy: %v", betaStatus)
			}
			if len(betaStatus["recent_errors"].([]any)) < 2 {
				t.Errorf("beta recent errors should be retained after recovery: %v", betaStatus)
			}
		}
	}

	// Audit trail records both single and batch tests.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?action=plugins.test", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) < 2 {
		t.Errorf("plugins.test audit entries = %s", rec.Body.String())
	}

	// Resetting the sandbox clears recent errors and failure state.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/plugins/beta/reset", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset beta: %d %s", rec.Code, rec.Body.String())
	}
	betaStatus = out["status"].(map[string]any)
	if _, exists := betaStatus["recent_errors"]; exists {
		t.Errorf("reset should clear recent_errors: %v", betaStatus)
	}
	if betaStatus["state"] != "healthy" {
		t.Errorf("reset beta state = %v", betaStatus["state"])
	}
}
