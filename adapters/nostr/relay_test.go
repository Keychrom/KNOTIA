package nostr_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/model"
	gonostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// testRelay is a minimal NIP-01 relay over WebSocket for tests.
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
			switch label {
			case "REQ":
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
					if matchesAny(filters, ev) {
						out, _ := json.Marshal([]any{"EVENT", subID, ev})
						_ = conn.Write(ctx, websocket.MessageText, out)
					}
				}
				eose, _ := json.Marshal([]any{"EOSE", subID})
				_ = conn.Write(ctx, websocket.MessageText, eose)
			case "EVENT":
				var ev gonostr.Event
				if json.Unmarshal(arr[1], &ev) != nil {
					continue
				}
				if ok, _ := ev.CheckSignature(); !ok {
					out, _ := json.Marshal([]any{"OK", ev.ID, false, "invalid: bad signature"})
					_ = conn.Write(ctx, websocket.MessageText, out)
					continue
				}
				r.mu.Lock()
				r.events = append(r.events, &ev)
				r.mu.Unlock()
				out, _ := json.Marshal([]any{"OK", ev.ID, true, ""})
				_ = conn.Write(ctx, websocket.MessageText, out)
			}
		}
	}))
	t.Cleanup(srv.Close)
	r.server = srv
	return r
}

func (r *testRelay) wsURL() string {
	return "ws" + strings.TrimPrefix(r.server.URL, "http")
}

func (r *testRelay) add(events ...*gonostr.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, events...)
}

func (r *testRelay) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func matchesAny(filters []gonostr.Filter, ev *gonostr.Event) bool {
	for _, f := range filters {
		if f.Matches(ev) {
			return true
		}
	}
	return false
}

func TestRelayReadAndPublishSignedEvent(t *testing.T) {
	relay := newTestRelay(t)
	sk := gonostr.GeneratePrivateKey()
	pk, err := gonostr.GetPublicKey(sk)
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}

	meta := &gonostr.Event{
		Kind:      gonostr.KindProfileMetadata,
		PubKey:    pk,
		CreatedAt: gonostr.Now(),
		Content:   `{"name":"alice","display_name":"Alice","about":"Nostr user","picture":"https://example.com/a.png","nip05":"alice@example.com"}`,
	}
	if err := meta.Sign(sk); err != nil {
		t.Fatalf("sign meta: %v", err)
	}
	note := &gonostr.Event{
		Kind:      gonostr.KindTextNote,
		PubKey:    pk,
		CreatedAt: gonostr.Now() - 60,
		Content:   "Hello Nostr",
		Tags:      gonostr.Tags{{"t", "knotia"}, {"e", "abc123", "", "reply"}},
	}
	if err := note.Sign(sk); err != nil {
		t.Fatalf("sign note: %v", err)
	}
	relay.add(meta, note)

	a := nostr.NewWithOptions([]string{relay.wsURL()}, relay.server.Client(), time.Now)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	npub, err := nip19.EncodePublicKey(pk)
	if err != nil {
		t.Fatalf("EncodePublicKey: %v", err)
	}
	profile, err := a.FetchProfile(ctx, npub)
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.ID != pk || profile.DisplayName != "Alice" || profile.Bio != "Nostr user" || profile.AvatarURL != "https://example.com/a.png" {
		t.Errorf("profile = %+v", profile)
	}
	if profile.Handle != "@alice@example.com" {
		t.Errorf("profile handle = %q", profile.Handle)
	}

	post, err := a.FetchPost(ctx, note.ID)
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Content != "Hello Nostr" || post.ObjectID != note.ID || post.SignatureReference != note.Sig {
		t.Errorf("post = %+v", post)
	}
	if post.Author.ID != pk || post.Author.DisplayName != "Alice" {
		t.Errorf("post author = %+v", post.Author)
	}
	if post.InReplyTo != "abc123" {
		t.Errorf("in_reply_to = %q, want abc123 (NIP-10 reply marker)", post.InReplyTo)
	}
	if len(post.Tags) != 1 || post.Tags[0].Name != "#knotia" {
		t.Errorf("tags = %+v", post.Tags)
	}
	if post.Visibility != model.VisibilityPublic {
		t.Errorf("visibility = %q", post.Visibility)
	}

	// bech32 note ID form.
	noteID, err := nip19.EncodeNote(note.ID)
	if err != nil {
		t.Fatalf("EncodeNote: %v", err)
	}
	if byBech32, err := a.FetchPost(ctx, noteID); err != nil || byBech32.ObjectID != post.ObjectID {
		t.Errorf("FetchPost(note1) = %v, err=%v", byBech32, err)
	}

	// Publish a client-signed note.
	out := &gonostr.Event{Kind: gonostr.KindTextNote, PubKey: pk, CreatedAt: gonostr.Now(), Content: "From KNOTIA client"}
	if err := out.Sign(sk); err != nil {
		t.Fatalf("sign outgoing: %v", err)
	}
	raw, _ := json.Marshal(out)
	id, pubkey, err := a.ParseSignedEventInfo(raw)
	if err != nil || id != out.ID || pubkey != pk {
		t.Fatalf("ParseSignedEventInfo = %q %q err=%v", id, pubkey, err)
	}
	before := relay.count()
	report, err := a.PublishSignedEvent(ctx, raw)
	if err != nil {
		t.Fatalf("PublishSignedEvent: %v", err)
	}
	if len(report.AcceptedRelays) != 1 || len(report.RejectedRelays) != 0 {
		t.Errorf("report = %+v", report)
	}
	if relay.count() != before+1 {
		t.Errorf("relay event count = %d, want %d", relay.count(), before+1)
	}

	// Tampered content invalidates the event.
	tampered := []byte(strings.Replace(string(raw), "From KNOTIA client", "tampered content", 1))
	if _, err := a.PublishSignedEvent(ctx, tampered); err == nil {
		t.Errorf("tampered event should fail validation")
	}
	if _, _, err := a.ParseSignedEventInfo([]byte(`{"kind":1}`)); err == nil {
		t.Errorf("incomplete event should fail validation")
	}
}

func TestVerifyOwnership(t *testing.T) {
	sk := gonostr.GeneratePrivateKey()
	otherKey := gonostr.GeneratePrivateKey()
	pk, _ := gonostr.GetPublicKey(sk)
	otherPk, _ := gonostr.GetPublicKey(otherKey)
	npub, _ := nip19.EncodePublicKey(pk)
	otherNpub, _ := nip19.EncodePublicKey(otherPk)

	now := time.Now()
	a := nostr.NewWithOptions([]string{"ws://127.0.0.1:1"}, nil, func() time.Time { return now })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	const challenge = "knotia-nostr-verify-123456"
	signProof := func(key, pub, content string, createdAt time.Time) string {
		t.Helper()
		ev := &gonostr.Event{Kind: 22242, PubKey: pub, CreatedAt: gonostr.Timestamp(createdAt.Unix()), Content: content, Tags: gonostr.Tags{{"relay", "wss://relay.example"}}}
		if err := ev.Sign(key); err != nil {
			t.Fatalf("sign proof: %v", err)
		}
		raw, _ := json.Marshal(ev)
		return string(raw)
	}

	validSig := signProof(sk, pk, challenge, now)
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: validSig}); err != nil {
		t.Fatalf("VerifyOwnership valid: %v", err)
	}
	// Wrong signing key.
	otherSig := signProof(otherKey, otherPk, challenge, now)
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: otherSig}); err == nil {
		t.Errorf("proof signed by a different key should fail")
	}
	// Wrong challenge.
	wrongContent := signProof(sk, pk, "some-other-challenge-123456", now)
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: wrongContent}); err == nil {
		t.Errorf("proof with wrong challenge should fail")
	}
	// Stale event.
	stale := signProof(sk, pk, challenge, now.Add(-11*time.Minute))
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: stale}); err == nil {
		t.Errorf("stale proof event should fail")
	}
	// Short challenge / wrong method / missing signature.
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "nostr-signature", Challenge: "short", Signature: validSig}); err == nil {
		t.Errorf("short challenge should fail")
	}
	if err := a.VerifyOwnership(ctx, npub, model.Proof{Method: "http-get", Challenge: challenge, Signature: validSig}); err == nil {
		t.Errorf("unsupported proof method should fail")
	}
	if err := a.VerifyOwnership(ctx, otherNpub, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: validSig}); err == nil {
		t.Errorf("identifier/key mismatch should fail")
	}

	// NIP-05 identity resolution (loopback HTTP is used for tests).
	nipSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/nostr.json" || r.URL.Query().Get("name") != "alice" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"names": map[string]string{"alice": pk}})
	}))
	defer nipSrv.Close()
	host := strings.TrimPrefix(nipSrv.URL, "http://")
	handle := "alice@" + host
	if hexKey, err := a.IdentityPubKeyHex(ctx, handle); err != nil || hexKey != pk {
		t.Fatalf("IdentityPubKeyHex(NIP-05) = %q err=%v", hexKey, err)
	}
	if err := a.VerifyOwnership(ctx, handle, model.Proof{Method: "nostr-signature", Challenge: challenge, Signature: validSig}); err != nil {
		t.Errorf("NIP-05 proof failed: %v", err)
	}
}
