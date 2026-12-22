package api_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

func TestAdminSettingsAPI(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)

	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{
		"listen_addr": "127.0.0.1:8787", "domain": "localhost", "instance_url": "http://localhost:8787",
		"cors_origin": "*", "web_dir": "", "knp_key_file": "var/knp-key.json",
		"state_file": "var/state.json", "database_url": "", "media_storage": "local",
		"media_dir": "var/media", "s3_endpoint": "", "s3_bucket": "", "s3_access_key": "",
		"s3_secret_key": "", "s3_region": "us-east-1", "s3_prefix": "knotia/",
		"nostr_relays": "", "atproto_jetstream": "wss://jetstream.example/subscribe",
		"feeds_allow_private": "false", "adapter_plugins": "", "demo": "false",
		"rpid": "localhost", "rp_origins": "http://localhost:8787", "edit_window": "",
	}
	hookCalls := 0
	var lastValues map[string]string
	srv.SetSettings(settingsStore, defaults, func(values map[string]string) error {
		hookCalls++
		lastValues = values
		if values["cors_origin"] == "bad" {
			return errors.New("cors rejected")
		}
		return nil
	})
	h := srv.Handler()
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated get settings status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin get settings status=%d, want 403", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin get settings: status=%d body=%s", rec.Code, rec.Body.String())
	}
	groups := out["groups"].([]any)
	if len(groups) == 0 || out["count"].(float64) < 20 {
		t.Errorf("settings groups/count = %v / %v", len(groups), out["count"])
	}

	// Update runtime values.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"edit_window": "24h", "feeds_allow_private": "true"},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch settings: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if v, ok := settingsStore.Get("edit_window"); !ok || v != "24h" {
		t.Errorf("stored edit_window = %q ok=%v", v, ok)
	}
	if v, ok := settingsStore.Get("feeds_allow_private"); !ok || v != "true" {
		t.Errorf("stored feeds_allow_private = %q ok=%v", v, ok)
	}
	if hookCalls != 1 || lastValues["edit_window"] != "24h" || lastValues["feeds_allow_private"] != "true" {
		t.Errorf("apply hook calls=%d values=%v", hookCalls, lastValues)
	}
	values := out["values"].(map[string]any)
	if values["edit_window"] != "24h" || values["feeds_allow_private"] != "true" {
		t.Errorf("response values = %v", values)
	}

	// Invalid duration, unknown key and apply failure leave the store intact.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"edit_window": "eventually"},
	}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid duration status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"unknown_key": "x"},
	}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown key status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"cors_origin": "bad"},
	}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("apply failure status=%d, want 400", rec.Code)
	}
	if _, ok := settingsStore.Get("cors_origin"); ok {
		t.Errorf("failed apply should roll back file store")
	}
	if v, _ := settingsStore.Get("edit_window"); v != "24h" {
		t.Errorf("failed apply changed other settings: %q", v)
	}

	// Setting a value back to the default removes the file override.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"edit_window": ""},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset edit_window: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := settingsStore.Get("edit_window"); ok {
		t.Errorf("default value should remove override")
	}
	if out["values"].(map[string]any)["edit_window"] != "" {
		t.Errorf("effective edit_window = %v", out["values"])
	}

	// Audit log records the change.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit", nil, adminToken)
	found := false
	for _, raw := range out["entries"].([]any) {
		if raw.(map[string]any)["action"] == "settings.update" {
			found = true
		}
	}
	if !found {
		t.Errorf("audit missing settings.update")
	}
}
