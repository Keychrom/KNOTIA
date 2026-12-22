package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	matrixadapter "github.com/knotia-project/knotia/adapters/matrix"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	matrixsync "github.com/knotia-project/knotia/server/matrix"
	"github.com/knotia-project/knotia/server/store"
)

func TestMatrixRoomsAndMessagesAPI(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/_matrix/client/v3/publicRooms":
			_ = json.NewEncoder(w).Encode(map[string]any{"chunk": []any{
				map[string]any{"room_id": "!room:test", "name": "API Room", "topic": "hello", "world_readable": true, "num_joined_members": 3},
				map[string]any{"room_id": "!other:test", "name": "Other Room"},
			}})
		case strings.HasPrefix(r.URL.Path, "/_matrix/client/v3/profile/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"displayname": "Alice", "avatar_url": "mxc://test/avatar"})
		case strings.Contains(r.URL.Path, "/messages"):
			if r.Header.Get("Authorization") != "Bearer test-token" {
				http.Error(w, `{"errcode":"M_MISSING_TOKEN"}`, http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"chunk": []any{
				map[string]any{
					"event_id": "$ev2", "type": "m.room.message", "sender": "@alice:test",
					"room_id": "!room:test", "origin_server_ts": now.UnixMilli(),
					"content": map[string]any{"msgtype": "m.text", "body": "newer"},
				},
				map[string]any{
					"event_id": "$ev1", "type": "m.room.message", "sender": "@alice:test",
					"room_id": "!room:test", "origin_server_ts": now.Add(-time.Minute).UnixMilli(),
					"content": map[string]any{"msgtype": "m.text", "body": "older"},
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	st := store.NewMemory()
	reg := adapter.NewRegistry(matrixadapter.NewWithOptions(mock.Client(), ""))
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	matrixAdapter := matrixadapter.NewWithOptions(mock.Client(), mock.URL)
	matrixAdapter.SetBaseURLs([]string{mock.URL})
	matrixAdapter.SetAccessToken("test-token")
	srv.SetMatrixService(matrixsync.NewService(st, matrixAdapter, mapper, clock, logger))
	h := srv.Handler()

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/matrix/rooms", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rooms status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["count"].(float64) != 2 {
		t.Fatalf("rooms count=%v body=%s", out["count"], rec.Body.String())
	}
	first := out["rooms"].([]any)[0].(map[string]any)
	if first["server"] != mock.URL || first["name"] != "API Room" {
		t.Errorf("room = %v", first)
	}
	servers := out["servers"].([]any)
	if len(servers) != 1 || servers[0] != mock.URL {
		t.Errorf("servers = %v", servers)
	}

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/matrix/rooms/%21room%3Atest/messages?limit=10", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages status=%d body=%s", rec.Code, rec.Body.String())
	}
	posts := out["posts"].([]any)
	if len(posts) != 2 {
		t.Fatalf("posts count=%d body=%s", len(posts), rec.Body.String())
	}
	if posts[0].(map[string]any)["content"] != "older" || posts[1].(map[string]any)["content"] != "newer" {
		t.Errorf("posts order = %v", posts)
	}
	room := out["room"].(map[string]any)
	if room["name"] != "API Room" || room["room_id"] != "!room:test" || room["server"] != mock.URL {
		t.Errorf("room = %v", room)
	}

	// Unknown homeserver and invalid limit are rejected.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/matrix/rooms?server=https://evil.example", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown server status=%d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/matrix/rooms/%21room%3Atest/messages?limit=999", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid limit status=%d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}

func TestMatrixAPINotConfigured(t *testing.T) {
	h, _ := newTestHandler(t)
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/matrix/rooms", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status=%d, want 503 (%s)", rec.Code, rec.Body.String())
	}
}
