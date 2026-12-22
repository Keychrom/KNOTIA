package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestAdminRelayManagement(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	var nostrCalls, apCalls, atprotoCalls, concrntCalls [][]model.Relay
	srv.SetRelayHooks(api.RelayHooks{
		Nostr: func(relays []model.Relay) {
			nostrCalls = append(nostrCalls, append([]model.Relay(nil), relays...))
		},
		ActivityPub: func(relays []model.Relay) {
			apCalls = append(apCalls, append([]model.Relay(nil), relays...))
		},
		ATProto: func(relays []model.Relay) {
			atprotoCalls = append(atprotoCalls, append([]model.Relay(nil), relays...))
		},
		Concrnt: func(relays []model.Relay) {
			concrntCalls = append(concrntCalls, append([]model.Relay(nil), relays...))
		},
	})
	h := srv.Handler()
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/relays", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/relays", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin list status=%d, want 403", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/relays", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Fatalf("initial relay list: status=%d body=%s", rec.Code, rec.Body.String())
	}

	badRequests := []map[string]any{
		{"protocol": "matrix", "url": "wss://matrix.example"},
		{"protocol": "nostr", "url": "https://relay.example"},
		{"protocol": "nostr", "url": ""},
		{"protocol": "activitypub", "url": "ftp://relay.example/actor"},
		{"protocol": "atproto", "url": "ftp://relay.example"},
	}
	for i, body := range badRequests {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", body, adminToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad relay #%d status=%d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}

	// Add a Nostr relay; hook fires with the stored list.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "nostr", "url": "wss://relay.example", "label": "Primary",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add nostr relay: status=%d body=%s", rec.Code, rec.Body.String())
	}
	nostrRelay := out["relay"].(map[string]any)
	nostrID := nostrRelay["id"].(string)
	if nostrRelay["protocol"] != "nostr" || nostrRelay["url"] != "wss://relay.example" || nostrRelay["enabled"] != true || nostrRelay["label"] != "Primary" {
		t.Errorf("nostr relay = %v", nostrRelay)
	}
	if len(nostrCalls) != 1 || len(nostrCalls[0]) != 1 || nostrCalls[0][0].URL != "wss://relay.example" {
		t.Errorf("nostr hook calls = %+v", nostrCalls)
	}
	// Duplicate (case-insensitive) conflicts.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "nostr", "url": "WSS://RELAY.EXAMPLE",
	}, adminToken)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate relay status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}

	// ActivityPub relay and AT Protocol relay (trailing slash normalized).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "activitypub", "url": "https://ap.relay.example/actor",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add activitypub relay: status=%d body=%s", rec.Code, rec.Body.String())
	}
	apID := out["relay"].(map[string]any)["id"].(string)
	if len(apCalls) != 1 || apCalls[0][0].URL != "https://ap.relay.example/actor" {
		t.Errorf("ap hook calls = %+v", apCalls)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "atproto", "url": "https://public.api.bsky.app/", "enabled": false,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add atproto relay: status=%d body=%s", rec.Code, rec.Body.String())
	}
	atRelay := out["relay"].(map[string]any)
	if atRelay["url"] != "https://public.api.bsky.app" || atRelay["enabled"] != false {
		t.Errorf("atproto relay = %v", atRelay)
	}
	if len(atprotoCalls) != 1 || atprotoCalls[0][0].Enabled {
		t.Errorf("atproto hook calls = %+v", atprotoCalls)
	}

	// List returns all three relays.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/relays", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Fatalf("relay list: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Disable the Nostr relay; hook receives enabled=false.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/relays/"+nostrID, map[string]any{"enabled": false}, adminToken)
	if rec.Code != http.StatusOK || out["relay"].(map[string]any)["enabled"] != false {
		t.Fatalf("disable relay: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(nostrCalls) != 2 || nostrCalls[1][0].Enabled {
		t.Errorf("nostr hook after disable = %+v", nostrCalls)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/relays/"+nostrID, map[string]any{}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("patch without enabled status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/relays/missing", map[string]any{"enabled": true}, adminToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("patch missing relay status=%d, want 404", rec.Code)
	}

	// Delete relays; hooks fire and records are removed.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/relays/"+nostrID, nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete nostr relay status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(nostrCalls) != 3 || len(nostrCalls[2]) != 0 {
		t.Errorf("nostr hook after delete = %+v", nostrCalls)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/relays/"+apID, nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete ap relay status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/relays", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("relay list after delete = %s", rec.Body.String())
	}

	// Jetstream ingest relays use ws:// or wss:// URLs.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "atproto", "url": "wss://jetstream.example/subscribe",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add atproto jetstream relay: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["relay"].(map[string]any)["url"] != "wss://jetstream.example/subscribe" {
		t.Errorf("atproto jetstream relay = %v", out["relay"])
	}

	// Concrnt servers use http(s) base URLs and fire the Concrnt hook.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "concrnt", "url": "https://ariake.concrnt.net/",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add concrnt server: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["relay"].(map[string]any)["url"] != "https://ariake.concrnt.net" {
		t.Errorf("concrnt server = %v", out["relay"])
	}
	if len(concrntCalls) != 1 || concrntCalls[0][0].URL != "https://ariake.concrnt.net" {
		t.Errorf("concrnt hook calls = %+v", concrntCalls)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/relays", map[string]any{
		"protocol": "concrnt", "url": "wss://not-http.example",
	}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("concrnt ws URL status=%d, want 400", rec.Code)
	}

	// Audit log records relay operations.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status=%d", rec.Code)
	}
	actions := map[string]bool{}
	for _, raw := range out["entries"].([]any) {
		actions[raw.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"relay.add", "relay.update", "relay.delete"} {
		if !actions[want] {
			t.Errorf("audit missing %s: %v", want, actions)
		}
	}
}
