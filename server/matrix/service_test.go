package matrix_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	matrixadapter "github.com/knotia-project/knotia/adapters/matrix"
	"github.com/knotia-project/knotia/server/interop"
	matrixsync "github.com/knotia-project/knotia/server/matrix"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestMatrixSyncIngestsPublicRoomMessages(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	messageRequests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/_matrix/client/v3/publicRooms":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"chunk": []any{
					map[string]any{
						"room_id": "!room:test", "name": "Test Room", "topic": "Matrix test room",
						"world_readable": true, "num_joined_members": 10,
					},
					map[string]any{
						"room_id": "!private:test", "name": "Private", "world_readable": false,
					},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/_matrix/client/v3/profile/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"displayname": "Alice Matrix",
				"avatar_url":  "mxc://test/avatar1",
			})
		case strings.Contains(r.URL.Path, "/messages"):
			mu.Lock()
			messageRequests++
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer test-token" {
				http.Error(w, `{"errcode":"M_MISSING_TOKEN"}`, http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"chunk": []any{
					map[string]any{
						"event_id": "$ev1", "type": "m.room.message", "sender": "@alice:test",
						"room_id": "!room:test", "origin_server_ts": now.UnixMilli(),
						"content": map[string]any{"msgtype": "m.text", "body": "Hello from Matrix"},
					},
					map[string]any{
						"event_id": "$ev2", "type": "m.room.message", "sender": "@alice:test",
						"room_id": "!room:test", "origin_server_ts": now.Add(-time.Minute).UnixMilli(),
						"content": map[string]any{
							"msgtype": "m.image", "body": "photo.png",
							"url":  "mxc://test/media123",
							"info": map[string]any{"mimetype": "image/png"},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := store.NewMemory()
	clock := func() time.Time { return now }
	adapter := matrixadapter.NewWithOptions(srv.Client(), srv.URL)
	adapter.SetAccessToken("test-token")
	mapper := interop.NewObjectMapper(clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := matrixsync.NewService(st, adapter, mapper, clock, logger)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ingested, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if ingested != 2 {
		t.Fatalf("ingested = %d, want 2", ingested)
	}
	textPost, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolMatrix, "!room:test/$ev1"))
	if err != nil {
		t.Fatalf("text post missing: %v", err)
	}
	if textPost.Content != "Hello from Matrix" || textPost.Author.DisplayName != "Alice Matrix" || textPost.Source.Protocol != model.ProtocolMatrix {
		t.Errorf("text post = %+v author=%+v", textPost, textPost.Author)
	}
	if textPost.Author.AvatarURL != srv.URL+"/_matrix/media/v3/download/test/avatar1" {
		t.Errorf("author avatar = %q", textPost.Author.AvatarURL)
	}
	imagePost, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolMatrix, "!room:test/$ev2"))
	if err != nil {
		t.Fatalf("image post missing: %v", err)
	}
	if len(imagePost.Attachments) != 1 || imagePost.Attachments[0].MediaType != "image/png" || imagePost.Attachments[0].URL != srv.URL+"/_matrix/media/v3/download/test/media123" {
		t.Errorf("image attachments = %+v", imagePost.Attachments)
	}
	if len(st.ListTimeline(0, model.ProtocolMatrix)) != 2 {
		t.Errorf("matrix timeline count = %d, want 2", len(st.ListTimeline(0, model.ProtocolMatrix)))
	}

	// Second sync is idempotent.
	ingested2, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("second SyncOnce: %v", err)
	}
	if ingested2 != 0 {
		t.Errorf("second sync ingested = %d, want 0", ingested2)
	}
	mu.Lock()
	reqs := messageRequests
	mu.Unlock()
	if reqs == 0 {
		t.Errorf("expected Matrix message requests")
	}
}

func TestMatrixProfileFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"displayname": "Bob", "avatar_url": "mxc://test/a"})
	}))
	defer srv.Close()
	a := matrixadapter.NewWithOptions(srv.Client(), srv.URL)
	profile, err := a.FetchProfile(context.Background(), "@bob:test")
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.Protocol != model.ProtocolMatrix || profile.DisplayName != "Bob" || profile.Instance != "test" || !strings.Contains(profile.AvatarURL, "/_matrix/media/v3/download/test/a") {
		t.Errorf("profile = %+v", profile)
	}
}
