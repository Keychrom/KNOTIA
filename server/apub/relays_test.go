package apub_test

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

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestActivityPubRelayDeliveryPublicOnly(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	var mu sync.Mutex
	delivered := []string{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/actor":
			w.Header().Set("Content-Type", "application/activity+json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     srv.URL + "/actor",
				"type":   "Service",
				"name":   "Test Relay",
				"inbox":  srv.URL + "/inbox",
				"outbox": srv.URL + "/outbox",
				"publicKey": map[string]any{
					"id": srv.URL + "/actor#main-key", "owner": srv.URL + "/actor", "publicKeyPem": "-----BEGIN PUBLIC KEY-----\n-----END PUBLIC KEY-----",
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/inbox":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			delivered = append(delivered, string(body))
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := apub.NewService(st, "https://local.test", "local.test", clock, logger)
	alice := &model.Account{ID: "urn:knotia:user:alice", Username: "alice", Handle: "@alice@local.test", DisplayName: "Alice", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	relay := &model.Relay{
		ID: model.NewID("relay"), Protocol: model.ProtocolActivityPub, URL: srv.URL + "/actor",
		Label: "Test Relay", Enabled: true, CreatedAt: now,
	}
	if err := st.AddRelay(relay); err != nil {
		t.Fatalf("AddRelay: %v", err)
	}
	post := model.Post{
		ID: "urn:knotia:post:relay1", Author: model.AuthorFromAccount(alice), Content: "relay me",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "urn:knotia:post:relay1", SourceInstance: "local.test", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	ctx := context.Background()
	deliveries := svc.DeliverPost(ctx, alice, post, nil)
	if len(deliveries) != 1 {
		t.Fatalf("relay deliveries = %+v", deliveries)
	}
	d := deliveries[0]
	if d.Status != model.DeliveryDelivered || d.Capability != "create" || d.Protocol != model.ProtocolActivityPub {
		t.Errorf("relay delivery = %+v", d)
	}
	mu.Lock()
	if len(delivered) != 1 || !strings.Contains(delivered[0], "relay me") || !strings.Contains(delivered[0], `"type":"Create"`) {
		t.Errorf("relay inbox received = %v", delivered)
	}
	mu.Unlock()

	// Non-public posts (unlisted/followers) must never go to relays.
	unlisted := post
	unlisted.ID = "urn:knotia:post:relay2"
	unlisted.Visibility = model.VisibilityUnlisted
	if res := svc.DeliverPost(ctx, alice, unlisted, nil); len(res) != 0 {
		t.Errorf("unlisted relay deliveries = %+v, want none", res)
	}
	followersOnly := post
	followersOnly.ID = "urn:knotia:post:relay3"
	followersOnly.Visibility = model.VisibilityFollowers
	if res := svc.DeliverPost(ctx, alice, followersOnly, nil); len(res) != 0 {
		t.Errorf("followers relay deliveries = %+v, want none", res)
	}
	mu.Lock()
	if len(delivered) != 1 {
		t.Errorf("relay received non-public posts: %d", len(delivered))
	}
	mu.Unlock()

	// Disabled relays receive nothing.
	if _, err := st.SetRelayEnabled(relay.ID, false); err != nil {
		t.Fatalf("SetRelayEnabled: %v", err)
	}
	post2 := post
	post2.ID = "urn:knotia:post:relay4"
	if res := svc.DeliverPost(ctx, alice, post2, nil); len(res) != 0 {
		t.Errorf("disabled relay deliveries = %+v, want none", res)
	}
	// Delete of a public post is also forwarded to enabled relays.
	if _, err := st.SetRelayEnabled(relay.ID, true); err != nil {
		t.Fatalf("SetRelayEnabled: %v", err)
	}
	res := svc.DeliverDelete(ctx, alice, post)
	if len(res) != 1 || res[0].Status != model.DeliveryDelivered || res[0].Capability != "delete" {
		t.Errorf("relay delete deliveries = %+v", res)
	}
	mu.Lock()
	if len(delivered) != 2 || !strings.Contains(delivered[1], `"type":"Delete"`) {
		t.Errorf("relay inbox after delete = %v", delivered)
	}
	mu.Unlock()
}
