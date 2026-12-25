package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/settings"
)

func TestSystemStatusAndMetrics(t *testing.T) {
	h, st, srv := newTestServer(t)
	adminID, adminToken, _ := registerAccount(t, h, "admin")
	_, bobToken, _ := registerAccount(t, h, "bob")

	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{"metrics_enabled": "true", "metrics_token": ""}
	srv.SetSettings(settingsStore, defaults, nil)

	// Create a post and an orphan media row to exercise store counters.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "metrics hello"}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := st.AddMedia(&model.Media{ID: "m1", AccountID: adminID, ContentType: "image/png", Size: 1234}); err != nil {
		t.Fatalf("add media: %v", err)
	}

	// Non-admin cannot read the admin system snapshot.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin system status: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous system status: status=%d", rec.Code)
	}

	// Open an SSE stream so sse_clients is reflected.
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/stream", nil)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	if line, err := reader.ReadString('\n'); err != nil || !strings.HasPrefix(line, "retry:") {
		t.Fatalf("unexpected stream first line %q err=%v", line, err)
	}
	if !waitForCondition(2*time.Second, func() bool {
		_, snap := doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, adminToken)
		clients, _ := snap["sse_clients"].(float64)
		return clients >= 1
	}) {
		t.Fatalf("sse_clients did not reflect the connected stream")
	}

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin system status: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(out["version"].(string), "0.8.") {
		t.Fatalf("unexpected version: %v", out["version"])
	}
	if out["go_version"] == "" || out["os"] == "" || out["arch"] == "" {
		t.Fatalf("missing runtime fields: %v", out)
	}
	if _, ok := out["uptime_seconds"]; !ok {
		t.Fatalf("missing uptime_seconds")
	}
	mem, ok := out["memory"].(map[string]any)
	if !ok || mem["alloc_bytes"] == nil || mem["gc_cycles"] == nil {
		t.Fatalf("missing memory stats: %v", out["memory"])
	}
	storeStats, ok := out["store"].(map[string]any)
	if !ok {
		t.Fatalf("missing store stats: %v", out)
	}
	if storeStats["accounts"].(float64) != 2 || storeStats["posts"].(float64) != 1 {
		t.Fatalf("unexpected store counts: %v", storeStats)
	}
	if storeStats["media_count"].(float64) != 1 || storeStats["media_orphans"].(float64) != 1 {
		t.Fatalf("unexpected media counts: %v", storeStats)
	}
	if storeStats["media_bytes"].(float64) != 1234 || storeStats["media_orphan_bytes"].(float64) != 1234 {
		t.Fatalf("unexpected media bytes: %v", storeStats)
	}
	if out["metrics_enabled"] != true || out["metrics_token_required"] != false {
		t.Fatalf("unexpected metrics flags: enabled=%v token=%v", out["metrics_enabled"], out["metrics_token_required"])
	}
	if plugins, ok := out["plugins"].(map[string]any); !ok || plugins["total"] == nil {
		t.Fatalf("missing plugin stats: %v", out["plugins"])
	}

	// Operator role also has overview scope and can read system status.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+bobIDFromList(t, h, adminToken), map[string]any{"role": "operator"}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set operator: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator system status: status=%d body=%s", rec.Code, rec.Body.String())
	}
	_ = adminID

	// Prometheus metrics are public while no token is configured.
	rec, _ = doJSON(t, h, http.MethodGet, "/metrics", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("metrics content type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"knotia_build_info{", "knotia_uptime_seconds ", "knotia_goroutines ",
		"knotia_memory_alloc_bytes ", "knotia_gc_cycles_total ", "knotia_sse_clients ",
		"knotia_store_accounts 2", "knotia_store_posts 1",
		"knotia_store_media_orphans 1", "knotia_deliveries_total ",
		"knotia_reports_open ", "knotia_plugins_total ",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics body missing %q:\n%s", want, body)
		}
	}

	// Token protection: wrong/missing token 401, Bearer or X-Metrics-Token accepted.
	if err := settingsStore.Replace(map[string]string{"metrics_token": "scrape-secret"}); err != nil {
		t.Fatalf("settings.Replace: %v", err)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/metrics", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("metrics without token: status=%d", rec.Code)
	}
	rec, _ = doJSONHeaders(t, h, http.MethodGet, "/metrics", nil, map[string]string{"Authorization": "Bearer wrong"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("metrics wrong token: status=%d", rec.Code)
	}
	rec, _ = doJSONHeaders(t, h, http.MethodGet, "/metrics", nil, map[string]string{"Authorization": "Bearer scrape-secret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics bearer token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSONHeaders(t, h, http.MethodGet, "/metrics", nil, map[string]string{"X-Metrics-Token": "scrape-secret"})
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics header token: status=%d", rec.Code)
	}

	// Snapshot reports token requirement.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, adminToken)
	if rec.Code != http.StatusOK || out["metrics_token_required"] != true {
		t.Fatalf("token flag: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Disabled metrics return 404.
	if err := settingsStore.Replace(map[string]string{"metrics_enabled": "false"}); err != nil {
		t.Fatalf("settings.Replace disabled: %v", err)
	}
	rec, _ = doJSONHeaders(t, h, http.MethodGet, "/metrics", nil, map[string]string{"Authorization": "Bearer scrape-secret"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled metrics: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, adminToken)
	if rec.Code != http.StatusOK || out["metrics_enabled"] != false {
		t.Fatalf("metrics_enabled flag: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Settings API exposes the new group.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings: status=%d", rec.Code)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), "metrics_enabled") || !strings.Contains(string(raw), "metrics_token") {
		t.Fatalf("settings response missing metrics keys")
	}
}

func bobIDFromList(t *testing.T, h http.Handler, adminToken string) string {
	t.Helper()
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/users", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list users: status=%d body=%s", rec.Code, rec.Body.String())
	}
	users, _ := out["users"].([]any)
	for _, item := range users {
		u, _ := item.(map[string]any)
		if u["username"] == "bob" {
			id, _ := u["id"].(string)
			return id
		}
	}
	t.Fatalf("bob not found in users list")
	return ""
}

func TestMetricsStreamClosedCount(t *testing.T) {
	// A stream that disconnects must decrement sse_clients.
	h, _, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "admin")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(settingsStore, map[string]string{"metrics_enabled": "true"}, nil)

	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	reader := bufio.NewReader(resp.Body)
	_, _ = reader.ReadString('\n')
	cancel()
	_ = resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if !waitForCondition(2*time.Second, func() bool {
		_, snap := doJSON(t, h, http.MethodGet, "/api/v1/admin/system", nil, adminToken)
		clients, _ := snap["sse_clients"].(float64)
		return clients == 0
	}) {
		t.Fatalf("sse_clients did not return to zero after disconnect")
	}
}
