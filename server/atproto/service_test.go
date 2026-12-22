package atproto_test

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

	"github.com/coder/websocket"
	atprotodapter "github.com/knotia-project/knotia/adapters/atproto"
	atprotosync "github.com/knotia-project/knotia/server/atproto"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestJetstreamIngestsPublicPosts(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	var mu sync.Mutex
	var lastQuery string
	profileRequests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/subscribe":
			mu.Lock()
			lastQuery = r.URL.RawQuery
			mu.Unlock()
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			msg, _ := json.Marshal(map[string]any{
				"did":     "did:plc:alice",
				"kind":    "commit",
				"time_us": now.UnixMicro(),
				"commit": map[string]any{
					"operation":  "create",
					"collection": "app.bsky.feed.post",
					"rkey":       "3kabc",
					"cid":        "bafyreijetstream",
					"record": map[string]any{
						"$type":     "app.bsky.feed.post",
						"text":      "Hello from Jetstream",
						"createdAt": now.Format(time.RFC3339),
						"facets": []any{
							map[string]any{"features": []any{
								map[string]any{"$type": "app.bsky.richtext.facet#tag", "tag": "knotia"},
								map[string]any{"$type": "app.bsky.richtext.facet#mention", "did": "did:plc:bob"},
							}},
						},
					},
				},
			})
			_ = conn.Write(r.Context(), websocket.MessageText, msg)
			// Keep the connection open until the client closes it.
			_, _, _ = conn.Read(context.Background())
		case r.URL.Path == "/xrpc/app.bsky.actor.getProfile":
			mu.Lock()
			profileRequests++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"did": "did:plc:alice", "handle": "alice.bsky.social", "displayName": "Alice",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := store.NewMemory()
	adapter := atprotodapter.NewWithOptions(srv.Client(), srv.URL)
	mapper := interop.NewObjectMapper(clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := atprotosync.NewService(st, adapter, mapper, clock, logger)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/subscribe"
	svc.SetEndpoints([]string{wsURL})
	svc.SetMaxPostsPerCycle(1)
	svc.SetWindow(2 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ingested, updated, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if ingested != 1 || updated != 0 {
		t.Fatalf("SyncOnce ingested=%d updated=%d, want 1/0", ingested, updated)
	}

	objectID := "at://did:plc:alice/app.bsky.feed.post/3kabc"
	post, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolATProto, objectID))
	if err != nil {
		t.Fatalf("ingested post missing: %v", err)
	}
	if post.Content != "Hello from Jetstream" || post.Author.ID != "did:plc:alice" || post.Author.DisplayName != "Alice" {
		t.Errorf("post = %+v author=%+v", post, post.Author)
	}
	if post.Source.Protocol != model.ProtocolATProto || post.Source.SourceObjectID != objectID {
		t.Errorf("source = %+v", post.Source)
	}
	if len(post.Tags) != 1 || post.Tags[0].Name != "#knotia" || len(post.Mentions) != 1 || post.Mentions[0] != "did:plc:bob" {
		t.Errorf("tags=%+v mentions=%v", post.Tags, post.Mentions)
	}
	if len(st.ListTimeline(0, model.ProtocolATProto)) != 1 {
		t.Errorf("atproto timeline count = %d, want 1", len(st.ListTimeline(0, model.ProtocolATProto)))
	}
	mu.Lock()
	if !strings.Contains(lastQuery, "wantedCollections=app.bsky.feed.post") || !strings.Contains(lastQuery, "format=json") {
		t.Errorf("jetstream query = %q", lastQuery)
	}
	mu.Unlock()

	// Repeated ingestion is idempotent and cached profiles avoid extra fetches.
	ingested2, updated2, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("second SyncOnce: %v", err)
	}
	if ingested2 != 0 || updated2 != 0 {
		t.Errorf("second SyncOnce ingested=%d updated=%d, want 0/0", ingested2, updated2)
	}
	mu.Lock()
	if profileRequests != 1 {
		t.Errorf("profile requests = %d, want 1 (cached)", profileRequests)
	}
	mu.Unlock()
}
