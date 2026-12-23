package atproto_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/rivo/uniseg"
)

func newBridgeTestAdapter(t *testing.T) (*atproto.Adapter, *mockATProto) {
	t.Helper()
	mock := newMockATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	a.SetBridgeCredentials("alice.example", "app-password")
	return a, mock
}

func TestATProtoBridgePublishAndLimits(t *testing.T) {
	a, mock := newBridgeTestAdapter(t)
	ctx := context.Background()
	if !a.BridgeConfigured() || a.BridgeIdentifier() != "alice.example" {
		t.Fatalf("bridge not configured: %+v", a.BridgeHandle())
	}
	res, err := a.PublishBridge(ctx, "Hello Bluesky #knotia", "Alice (@alice@social.example)")
	if err != nil {
		t.Fatalf("PublishBridge: %v", err)
	}
	if !res.Delivered || !strings.HasPrefix(res.ObjectID, "at://did:plc:alice/app.bsky.feed.post/") {
		t.Errorf("result = %+v", res)
	}
	if a.BridgeHandle() != "alice.example" {
		t.Errorf("bridge handle = %q", a.BridgeHandle())
	}
	mock.mu.Lock()
	rec := mock.records[len(mock.records)-1]
	mock.mu.Unlock()
	text, _ := rec.Record["text"].(string)
	if !strings.Contains(text, "Hello Bluesky #knotia") || !strings.Contains(text, "via KNOTIA") || !strings.Contains(text, "Alice (@alice@social.example)") {
		t.Errorf("bridge text = %q", text)
	}
	facets, _ := rec.Record["facets"].([]any)
	if len(facets) == 0 {
		t.Errorf("expected hashtag facet in %+v", rec.Record)
	}

	// Overlong content is truncated to AT Protocol's 300 grapheme / 3000 byte
	// limits while retaining the provenance suffix.
	long := strings.Repeat("a", 400)
	res, err = a.PublishBridge(ctx, long, "Alice")
	if err != nil {
		t.Fatalf("PublishBridge long: %v", err)
	}
	if res.Note == "" {
		t.Errorf("expected truncation note")
	}
	mock.mu.Lock()
	rec = mock.records[len(mock.records)-1]
	mock.mu.Unlock()
	text, _ = rec.Record["text"].(string)
	if uniseg.GraphemeClusterCount(text) > 300 || utf8.RuneCountInString(text) > 300 || len(text) > 3000 {
		t.Errorf("long bridge text exceeds limits: graphemes=%d bytes=%d", uniseg.GraphemeClusterCount(text), len(text))
	}
	if !strings.HasSuffix(text, "via KNOTIA") || !strings.Contains(text, "…") {
		t.Errorf("long bridge text = %q", text)
	}

	// Emoji grapheme clusters are counted as graphemes, not bytes.
	emoji := strings.Repeat("👨‍👩‍👧‍👦", 310)
	_, err = a.PublishBridge(ctx, emoji, "")
	if err != nil {
		t.Fatalf("PublishBridge emoji: %v", err)
	}
	mock.mu.Lock()
	rec = mock.records[len(mock.records)-1]
	mock.mu.Unlock()
	text, _ = rec.Record["text"].(string)
	if uniseg.GraphemeClusterCount(text) > 300 || len(text) > 3000 {
		t.Errorf("emoji bridge text exceeds limits: graphemes=%d bytes=%d", uniseg.GraphemeClusterCount(text), len(text))
	}
}

func TestATProtoPersonalPublishRejectsAttachmentsAndOverlongText(t *testing.T) {
	a, _ := newBridgeTestAdapter(t)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	if _, _, _, err := a.CreateSession(ctx, accountID, "alice.example", "app-password"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, Handle: "@alice@social.example", LocalAccountID: accountID}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "with image", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "https://example.test/a.png", MediaType: "image/png"}},
	}); err == nil {
		t.Errorf("attachments should be rejected by text-only AT Protocol adapter")
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: strings.Repeat("あ", 301), Visibility: model.VisibilityPublic,
	}); err == nil {
		t.Errorf("301 graphemes should be rejected")
	}
}

func TestATProtoBridgeUsesArbitraryPDS(t *testing.T) {
	mock := newMockATProto(t)
	// Treat the mock PDS as a non-Bluesky AT Protocol PDS (for example Blacksky
	// or a self-hosted PDS) via explicit PDS override with a DID identifier.
	a := atproto.NewWithOptions(mock.server.Client(), "http://127.0.0.1:1")
	a.SetBridgeCredentials("did:plc:alice", "app-password")
	a.SetBridgePDS(mock.server.URL)
	if !a.BridgeConfigured() || a.BridgePDS() != mock.server.URL {
		t.Fatalf("bridge config = configured %v pds %q", a.BridgeConfigured(), a.BridgePDS())
	}
	ctx := context.Background()
	res, err := a.PublishBridge(ctx, "post through custom PDS", "Alice")
	if err != nil {
		t.Fatalf("PublishBridge via custom PDS: %v", err)
	}
	if !res.Delivered || !strings.HasPrefix(res.ObjectID, "at://did:plc:alice/app.bsky.feed.post/") {
		t.Errorf("result = %+v", res)
	}
	if a.BridgeHandle() != "alice.example" || a.BridgePDS() != mock.server.URL {
		t.Errorf("session handle %q pds %q", a.BridgeHandle(), a.BridgePDS())
	}
	mock.mu.Lock()
	defer mock.mu.Unlock()
	if len(mock.records) != 1 || mock.records[0].Repo != "did:plc:alice" || mock.records[0].Collection != "app.bsky.feed.post" {
		t.Errorf("records = %+v", mock.records)
	}
}
