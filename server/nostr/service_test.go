package nostr_test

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
	nostradapter "github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	nostrsync "github.com/knotia-project/knotia/server/nostr"
	"github.com/knotia-project/knotia/server/store"
	gonostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

type testRelay struct {
	server *httptest.Server
	mu     sync.Mutex
	events []*gonostr.Event
}

func newTestRelay(t *testing.T) *testRelay {
	t.Helper()
	r := &testRelay{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := context.Background()
		for {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var arr []json.RawMessage
			if json.Unmarshal(msg, &arr) != nil || len(arr) < 2 {
				continue
			}
			var label string
			_ = json.Unmarshal(arr[0], &label)
			if label != "REQ" {
				continue
			}
			var subID string
			_ = json.Unmarshal(arr[1], &subID)
			filters := make([]gonostr.Filter, 0)
			for _, raw := range arr[2:] {
				var f gonostr.Filter
				if json.Unmarshal(raw, &f) == nil {
					filters = append(filters, f)
				}
			}
			r.mu.Lock()
			events := append([]*gonostr.Event(nil), r.events...)
			r.mu.Unlock()
			for _, ev := range events {
				for _, f := range filters {
					if f.Matches(ev) {
						out, _ := json.Marshal([]any{"EVENT", subID, ev})
						_ = conn.Write(ctx, websocket.MessageText, out)
						break
					}
				}
			}
			eose, _ := json.Marshal([]any{"EOSE", subID})
			_ = conn.Write(ctx, websocket.MessageText, eose)
		}
	}))
	t.Cleanup(srv.Close)
	r.server = srv
	return r
}

func (r *testRelay) wsURL() string { return "ws" + strings.TrimPrefix(r.server.URL, "http") }

func (r *testRelay) add(events ...*gonostr.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, events...)
}

func signedEvent(t *testing.T, sk string, kind int, tags gonostr.Tags, content string) *gonostr.Event {
	t.Helper()
	pk, err := gonostr.GetPublicKey(sk)
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}
	ev := &gonostr.Event{Kind: kind, PubKey: pk, CreatedAt: gonostr.Now(), Tags: tags, Content: content}
	if err := ev.Sign(sk); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	return ev
}

func TestSyncAccountIngestsFollowedNotesAndEngagement(t *testing.T) {
	relay := newTestRelay(t)
	now := time.Now()

	aliceSK := gonostr.GeneratePrivateKey()
	alicePK, _ := gonostr.GetPublicKey(aliceSK)
	bobSK := gonostr.GeneratePrivateKey()
	bobPK, _ := gonostr.GetPublicKey(bobSK)
	carolSK := gonostr.GeneratePrivateKey()
	carolPK, _ := gonostr.GetPublicKey(carolSK)

	// Alice's contact list follows Bob.
	contactList := signedEvent(t, aliceSK, 3, gonostr.Tags{{"p", bobPK}}, "")
	// Bob's metadata and note.
	bobMeta := signedEvent(t, bobSK, 0, nil, `{"name":"bob","display_name":"Bob","about":"Nostr author"}`)
	bobNote := signedEvent(t, bobSK, 1, gonostr.Tags{{"t", "knotia"}}, "Bob on Nostr")
	// Carol likes (kind 7, "+") and reposts (kind 6) Bob's note.
	carolLike := signedEvent(t, carolSK, 7, gonostr.Tags{{"e", bobNote.ID}, {"p", bobPK}}, "+")
	carolRepost := signedEvent(t, carolSK, 6, gonostr.Tags{{"e", bobNote.ID}, {"p", bobPK}}, "")
	relay.add(contactList, bobMeta, bobNote, carolLike, carolRepost)

	st := store.NewMemory()
	alice := &model.Account{ID: "urn:knotia:user:alice", Username: "alice", Handle: "@alice@social.example", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	aliceNpub, _ := nip19.EncodePublicKey(alicePK)
	if err := st.AddIdentity(&model.LinkedIdentity{
		ID: model.NewID("identity"), AccountID: alice.ID, Protocol: model.ProtocolNostr,
		Identifier: aliceNpub, Verified: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("AddIdentity: %v", err)
	}

	clock := func() time.Time { return now }
	adapter := nostradapter.NewWithOptions([]string{relay.wsURL()}, relay.server.Client(), clock)
	mapper := interop.NewObjectMapper(clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := nostrsync.NewService(st, adapter, mapper, clock, logger)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ingested, reactions, err := svc.SyncAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("SyncAccount: %v", err)
	}
	if ingested != 1 {
		t.Fatalf("ingested = %d, want 1", ingested)
	}
	if reactions != 2 {
		t.Fatalf("reactions = %d, want 2 (like + repost)", reactions)
	}

	noteKey := interop.CanonicalRemoteID(model.ProtocolNostr, bobNote.ID)
	post, err := st.GetPost(noteKey)
	if err != nil {
		t.Fatalf("ingested note missing: %v", err)
	}
	if post.Content != "Bob on Nostr" || post.Author.ID != bobPK || post.Author.DisplayName != "Bob" {
		t.Errorf("ingested post = %+v author=%+v", post, post.Author)
	}
	if post.Source.Protocol != model.ProtocolNostr || post.Source.SourceObjectID != bobNote.ID {
		t.Errorf("ingested source = %+v", post.Source)
	}
	summary := st.SummarizeReactions(noteKey)
	if summary.Likes != 1 || summary.Reposts != 1 {
		t.Errorf("summary = %+v, want 1 like and 1 repost", summary)
	}
	reactionsList := st.ListReactions(noteKey)
	foundCarol := false
	for _, r := range reactionsList {
		if r.Actor.ID == carolPK && r.Protocol == model.ProtocolNostr {
			foundCarol = true
		}
	}
	if !foundCarol {
		t.Errorf("carol's reactions missing: %+v", reactionsList)
	}

	// A second sync is idempotent.
	ingested2, reactions2, err := svc.SyncAccount(ctx, alice.ID)
	if err != nil {
		t.Fatalf("second SyncAccount: %v", err)
	}
	if ingested2 != 0 || reactions2 != 0 {
		t.Errorf("second sync ingested=%d reactions=%d, want 0/0", ingested2, reactions2)
	}
}

func TestSyncGlobalIngestsNotesWithoutLinkedIdentity(t *testing.T) {
	relay := newTestRelay(t)
	now := time.Now()

	authorSK := gonostr.GeneratePrivateKey()
	authorPK, _ := gonostr.GetPublicKey(authorSK)
	note := signedEvent(t, authorSK, 1, gonostr.Tags{{"t", "knotia"}}, "Public note from the nostr firehose")
	// Relays sometimes carry encrypted payloads as kind 1; global sync skips them.
	spam := signedEvent(t, authorSK, 1, nil, `{"iv":"aL3cnqkv6nw94dSZxcXN9Q==","ct":"x"}`)
	relay.add(note, spam)

	// No accounts and no linked identities: global sync must still ingest.
	st := store.NewMemory()
	clock := func() time.Time { return now }
	adapter := nostradapter.NewWithOptions([]string{relay.wsURL()}, relay.server.Client(), clock)
	mapper := interop.NewObjectMapper(clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := nostrsync.NewService(st, adapter, mapper, clock, logger)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ingested, err := svc.SyncGlobal(ctx)
	if err != nil {
		t.Fatalf("SyncGlobal: %v", err)
	}
	if ingested != 1 {
		t.Fatalf("global ingested = %d, want 1", ingested)
	}
	post, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolNostr, note.ID))
	if err != nil {
		t.Fatalf("global note missing: %v", err)
	}
	if post.Content != "Public note from the nostr firehose" || post.Author.ID != authorPK || post.Source.Protocol != model.ProtocolNostr {
		t.Errorf("global post = %+v author=%+v", post, post.Author)
	}
	if len(st.ListTimeline(0, model.ProtocolNostr)) != 1 {
		t.Errorf("nostr timeline count = %d, want 1", len(st.ListTimeline(0, model.ProtocolNostr)))
	}
	// A second global sync is idempotent.
	ingested2, err := svc.SyncGlobal(ctx)
	if err != nil {
		t.Fatalf("second SyncGlobal: %v", err)
	}
	if ingested2 != 0 {
		t.Errorf("second global sync ingested = %d, want 0", ingested2)
	}
}
