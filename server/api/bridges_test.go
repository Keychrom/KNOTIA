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
}

func (f *fakeNostrBridge) BridgeInfo() (bool, string, string) {
	return f.configured, f.pubkey, f.npub
}

func (f *fakeNostrBridge) PublishBridgeNote(ctx context.Context, content string, tags [][]string) (*nostradapter.PublishReport, error) {
	f.contents = append(f.contents, content)
	f.tags = append(f.tags, tags)
	return &nostradapter.PublishReport{EventID: "ev-bridge", AcceptedRelays: []string{"wss://relay.test"}, RejectedRelays: []string{}}, nil
}

type fakeATProtoBridge struct {
	configured bool
	identifier string
}

func (f *fakeATProtoBridge) BridgeConfigured() bool   { return f.configured }
func (f *fakeATProtoBridge) BridgeIdentifier() string { return f.identifier }
func (f *fakeATProtoBridge) BridgeHandle() string     { return f.identifier }
func (f *fakeATProtoBridge) BridgePDS() string        { return "https://pds.blacksky.example" }

func newBridgeTestServer(t *testing.T) (http.Handler, *fakeNostrBridge, *fakeATProtoBridge) {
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
	atprotoBridge := &fakeATProtoBridge{configured: true, identifier: "bridge.bsky.social"}
	srv.SetNostrBridge(nostrBridge)
	srv.SetATProtoBridge(atprotoBridge)
	return srv.Handler(), nostrBridge, atprotoBridge
}

func TestBridgeStatusAndNostrBridgePost(t *testing.T) {
	h, nostrBridge, _ := newBridgeTestServer(t)
	_, token, _ := registerAccount(t, h, "bridgeuser")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/bridges", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bridges status=%d body=%s", rec.Code, rec.Body.String())
	}
	nostr := out["nostr"].(map[string]any)
	atproto := out["atproto"].(map[string]any)
	if nostr["configured"] != true || nostr["npub"] != "npub1bridge" {
		t.Errorf("nostr status = %v", nostr)
	}
	if atproto["configured"] != true || atproto["identifier"] != "bridge.bsky.social" || atproto["pds"] != "https://pds.blacksky.example" {
		t.Errorf("atproto status = %v", atproto)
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
	h, _, _ := newBridgeTestServer(t)
	_, token, _ := registerAccount(t, h, "bridgeuser2")
	// Unconfigured bridge returns 503.
	h2, nostrBridge, _ := newBridgeTestServer(t)
	nostrBridge.configured = false
	_, token2, _ := registerAccount(t, h2, "bridgeuser3")
	rec, _ := doJSON(t, h2, http.MethodPost, "/api/v1/nostr/bridge/post", map[string]any{"content": "hello"}, token2)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured bridge status=%d, want 503", rec.Code)
	}
	_ = h
	_ = token
}
