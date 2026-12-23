package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type fakeNostrPublisher struct {
	pubkey          string
	accepted, total int
	publishErr      error
	published       int
}

func (f *fakeNostrPublisher) ParseSignedEventInfo(raw []byte) (string, string, error) {
	if !strings.Contains(string(raw), "content") {
		return "", "", adapter.ErrNotFound
	}
	return "event-id-1", f.pubkey, nil
}

func (f *fakeNostrPublisher) PublishSignedEventInfo(ctx context.Context, raw []byte) (int, int, error) {
	f.published++
	return f.accepted, f.total, f.publishErr
}

func (f *fakeNostrPublisher) IdentityPubKeyHex(ctx context.Context, identifier string) (string, error) {
	if strings.Contains(identifier, "other") {
		return "other-pubkey", nil
	}
	return f.pubkey, nil
}

func TestNostrEventPublishAuthorization(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(activitypub.New(), nostr.New(), atproto.New())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	pub := &fakeNostrPublisher{pubkey: "alice-pubkey", accepted: 1, total: 2}
	srv.SetNostrPublisher(pub)
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	body := map[string]any{"id": "event-id-1", "kind": 1, "content": "hello nostr", "pubkey": "alice-pubkey"}

	// Unauthenticated request is rejected.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", body)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated publish: status=%d, want 401", rec.Code)
	}

	// No linked Nostr identity yet -> forbidden.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", body, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Errorf("publish without linked identity: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if pub.published != 0 {
		t.Errorf("event was published without authorization")
	}

	// Verified linked identity for a different pubkey -> forbidden.
	if err := st.AddIdentity(&model.LinkedIdentity{ID: model.NewID("identity"), AccountID: aliceID, Protocol: model.ProtocolNostr, Identifier: "npub1other", Verified: true, CreatedAt: now}); err != nil {
		t.Fatalf("add identity: %v", err)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", body, aliceToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("publish with mismatched identity: status=%d, want 403", rec.Code)
	}

	// Verified linked identity matching the event pubkey -> accepted.
	if err := st.AddIdentity(&model.LinkedIdentity{ID: model.NewID("identity"), AccountID: aliceID, Protocol: model.ProtocolNostr, Identifier: "npub1alice", Verified: true, CreatedAt: now}); err != nil {
		t.Fatalf("add identity: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", body, aliceToken)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("publish accepted: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["event_id"] != "event-id-1" || out["accepted_relays"].(float64) != 1 || out["total_relays"].(float64) != 2 {
		t.Errorf("publish response = %v", out)
	}
	if pub.published != 1 {
		t.Errorf("published count = %d, want 1", pub.published)
	}

	// Malformed event -> 400.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nostr/events", strings.NewReader(`{"kind":1}`))
	req.Header.Set("Authorization", "Bearer "+aliceToken)
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, req)
	if badRec.Code != http.StatusBadRequest {
		t.Errorf("malformed event status=%d body=%s", badRec.Code, badRec.Body.String())
	}
	var decode map[string]any
	_ = json.Unmarshal(badRec.Body.Bytes(), &decode)
	if code := errorCode(t, decode); code != "invalid_event" {
		t.Errorf("malformed event code = %q", code)
	}
}

func TestNostrClientSignedReactionUpdatesViewerState(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(activitypub.New(), nostr.New(), atproto.New())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	pub := &fakeNostrPublisher{pubkey: "alice-pubkey", accepted: 1, total: 2}
	srv.SetNostrPublisher(pub)
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	if err := st.AddIdentity(&model.LinkedIdentity{
		ID: model.NewID("identity"), AccountID: aliceID, Protocol: model.ProtocolNostr,
		Identifier: "npub1alice", Verified: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("add identity: %v", err)
	}
	if err := st.CreatePost(&model.Post{
		ID: "nostr-post-1", Author: model.Author{Protocol: model.ProtocolNostr, ID: "bob-pubkey", Handle: "@bob"},
		Content: "nostr note", Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolNostr, CanonicalObjectID: "nostr-post-1", SourceObjectID: "target-note"},
	}); err != nil {
		t.Fatalf("create nostr post: %v", err)
	}

	// Client-signed kind 7 emoji reaction is mirrored into the local store.
	reactBody := map[string]any{
		"id": "react-event-1", "pubkey": "alice-pubkey", "kind": 7, "content": "🔥",
		"created_at": now.Unix(),
		"tags":       [][]string{{"e", "target-note"}, {"p", "bob-pubkey"}, {"emoji", "🔥", "https://cdn.example/fire.png"}},
	}
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", reactBody, aliceToken)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("publish reaction: %d %s", rec.Code, rec.Body.String())
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/posts/nostr-post-1", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET post: %d", rec.Code)
	}
	reactions := out["reactions"].(map[string]any)
	if reactions["emojis"].(map[string]any)["🔥"].(float64) != 1 {
		t.Errorf("emojis = %v", reactions["emojis"])
	}
	if reactions["emoji_urls"].(map[string]any)["🔥"] != "https://cdn.example/fire.png" {
		t.Errorf("emoji_urls = %v", reactions["emoji_urls"])
	}
	viewerEmojis, _ := reactions["viewer_emojis"].([]any)
	if len(viewerEmojis) != 1 || viewerEmojis[0] != "🔥" {
		t.Errorf("viewer_emojis = %v", reactions["viewer_emojis"])
	}
	if reactions["by_protocol"].(map[string]any)["knotia"].(map[string]any)["emojis"].(map[string]any)["🔥"].(float64) != 1 {
		t.Errorf("by_protocol = %v", reactions["by_protocol"])
	}

	// NIP-09 deletion removes the local reaction.
	deleteBody := map[string]any{
		"id": "delete-event-1", "pubkey": "alice-pubkey", "kind": 5, "content": "",
		"created_at": now.Unix() + 1,
		"tags":       [][]string{{"e", "react-event-1"}, {"k", "7"}},
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", deleteBody, aliceToken)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("publish delete: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/nostr-post-1", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET post after delete: %d", rec.Code)
	}
	reactions = out["reactions"].(map[string]any)
	if _, ok := reactions["emojis"]; ok {
		t.Errorf("emoji persisted after deletion: %v", reactions["emojis"])
	}
	if reactions["viewer_emojis"] != nil {
		t.Errorf("viewer_emojis persisted after deletion: %v", reactions["viewer_emojis"])
	}

	// Client-signed like event toggles viewer_liked.
	likeBody := map[string]any{
		"id": "like-event-1", "pubkey": "alice-pubkey", "kind": 7, "content": "+",
		"created_at": now.Unix() + 2,
		"tags":       [][]string{{"e", "target-note"}, {"p", "bob-pubkey"}},
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/nostr/events", likeBody, aliceToken)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("publish like: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/nostr-post-1", nil, aliceToken)
	reactions = out["reactions"].(map[string]any)
	if reactions["viewer_liked"] != true || reactions["viewer_like_event_id"] != "like-event-1" {
		t.Errorf("viewer_liked state = %v", reactions)
	}
}
