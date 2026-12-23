package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	nostradapter "github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

type fakeNostrBridge struct {
	configured bool
	pubkey     string
	npub       string
	contents   []string
	tags       [][][]string
	deleted    [][]string
}

func (f *fakeNostrBridge) BridgeInfo() (bool, string, string) {
	return f.configured, f.pubkey, f.npub
}

func (f *fakeNostrBridge) PublishBridgeNote(ctx context.Context, content string, tags [][]string) (*nostradapter.PublishReport, error) {
	f.contents = append(f.contents, content)
	f.tags = append(f.tags, tags)
	return &nostradapter.PublishReport{EventID: "ev-bridge", AcceptedRelays: []string{"wss://relay.test"}, RejectedRelays: []string{}}, nil
}

func (f *fakeNostrBridge) PublishBridgeDeletion(ctx context.Context, eventIDs []string) (string, int, int, error) {
	f.deleted = append(f.deleted, append([]string(nil), eventIDs...))
	return "del-evt", 1, 1, nil
}

func newBridgeTestServer(t *testing.T) (http.Handler, *fakeNostrBridge) {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	nostrBridge := &fakeNostrBridge{configured: true, pubkey: "abcdef", npub: "npub1bridge"}
	srv.SetNostrBridge(nostrBridge)
	return srv.Handler(), nostrBridge
}

func TestBridgeStatusAndNostrBridgePost(t *testing.T) {
	h, nostrBridge := newBridgeTestServer(t)
	_, token, _ := registerAccount(t, h, "bridgeuser")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/bridges", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bridges status=%d body=%s", rec.Code, rec.Body.String())
	}
	nostr := out["nostr"].(map[string]any)
	if nostr["configured"] != true || nostr["npub"] != "npub1bridge" {
		t.Errorf("nostr status = %v", nostr)
	}
	if _, hasATProto := out["atproto"]; hasATProto {
		t.Errorf("instance AT Protocol bridge must not be exposed: %v", out)
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/nostr/bridge/post", map[string]any{"content": "hello"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated bridge post status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/nostr/bridge/post", map[string]any{"content": "  "}, token)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty bridge post status=%d, want 400", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/nostr/bridge/post", map[string]any{
		"content": "hello from KNOTIA #knotia",
	}, token)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("bridge post status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["event_id"] != "ev-bridge" || out["npub"] != "npub1bridge" || out["accepted_relays"].(float64) != 1 {
		t.Errorf("bridge post response = %v", out)
	}
	if len(nostrBridge.contents) != 1 {
		t.Fatalf("bridge contents = %v", nostrBridge.contents)
	}
	if !strings.Contains(nostrBridge.contents[0], "hello from KNOTIA #knotia") || !strings.Contains(nostrBridge.contents[0], "via KNOTIA") {
		t.Errorf("bridge note content = %q", nostrBridge.contents[0])
	}
	var hasClient, hasHashtag bool
	for _, tag := range nostrBridge.tags[0] {
		if len(tag) == 2 && tag[0] == "client" && tag[1] == "knotia" {
			hasClient = true
		}
		if len(tag) == 2 && tag[0] == "t" && tag[1] == "knotia" {
			hasHashtag = true
		}
	}
	if !hasClient || !hasHashtag {
		t.Errorf("bridge tags = %v", nostrBridge.tags[0])
	}
}

func TestNostrBridgeUnavailable(t *testing.T) {
	h, _ := newBridgeTestServer(t)
	_, token, _ := registerAccount(t, h, "bridgeuser2")
	// Unconfigured bridge returns 503.
	h2, nostrBridge := newBridgeTestServer(t)
	nostrBridge.configured = false
	_, token2, _ := registerAccount(t, h2, "bridgeuser3")
	rec, _ := doJSON(t, h2, http.MethodPost, "/api/v1/nostr/bridge/post", map[string]any{"content": "hello"}, token2)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured bridge status=%d, want 503", rec.Code)
	}
	_ = h
	_ = token
}
