package apub_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/model"
)

func TestRelaySubscriptionNormalizesInboxURLAndSubscribes(t *testing.T) {
	local := newLocalEnv(t)
	// Registering the first account provides the admin actor used as relay
	// subscriber.
	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: status=%d body=%v", status, out)
	}

	priv, pub, err := apub.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	_ = priv
	var mu sync.Mutex
	delivered := make([]map[string]any, 0)
	var relay *httptest.Server
	relay = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/actor":
			w.Header().Set("Content-Type", "application/activity+json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                relay.URL + "/actor",
				"type":              "Group",
				"preferredUsername": "relay",
				"name":              "Test Relay",
				"inbox":             relay.URL + "/inbox",
				"publicKey": map[string]any{
					"id": relay.URL + "/actor#main-key", "owner": relay.URL + "/actor", "publicKeyPem": pub,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/inbox":
			body, _ := io.ReadAll(r.Body)
			var act map[string]any
			_ = json.Unmarshal(body, &act)
			mu.Lock()
			delivered = append(delivered, act)
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer relay.Close()

	// The admin pasted the relay's /inbox URL instead of its actor URL.
	relayConfig := model.Relay{
		ID: "urn:knotia:relay:test", Protocol: model.ProtocolActivityPub,
		URL: relay.URL + "/inbox", Enabled: true, CreatedAt: local.now,
	}
	if err := local.store.AddRelay(&relayConfig); err != nil {
		t.Fatalf("AddRelay: %v", err)
	}
	local.apub.SyncRelays(context.Background(), []model.Relay{relayConfig})

	// Stored URL stays the Mastodon/Misskey-style inbox URL.
	stored, err := local.store.GetRelay(relayConfig.ID)
	if err != nil {
		t.Fatalf("GetRelay: %v", err)
	}
	if stored.URL != relay.URL+"/inbox" {
		t.Errorf("stored relay URL = %q, want %q", stored.URL, relay.URL+"/inbox")
	}
	mu.Lock()
	if len(delivered) != 1 {
		t.Fatalf("relay received %d deliveries, want 1 Follow: %v", len(delivered), delivered)
	}
	follow := delivered[0]
	mu.Unlock()
	if follow["type"] != "Follow" || follow["object"] != apub.PublicCollection || follow["actor"] != local.url+"/users/bob" {
		t.Errorf("relay Follow = %v", follow)
	}
	// A repeated sync does not send duplicate Follows.
	local.apub.SyncRelays(context.Background(), []model.Relay{*stored})
	mu.Lock()
	if len(delivered) != 1 {
		t.Errorf("duplicate relay Follows: %d", len(delivered))
	}
	mu.Unlock()

	// Disabling the relay triggers an Undo Follow.
	local.apub.SyncRelays(context.Background(), nil)
	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 2 {
		t.Fatalf("relay deliveries after disable = %d, want 2", len(delivered))
	}
	undo := delivered[1]
	if undo["type"] != "Undo" || undo["actor"] != local.url+"/users/bob" {
		t.Errorf("relay Undo = %v", undo)
	}
}

func TestInboundRelayForwardedCreateAccepted(t *testing.T) {
	local := newLocalEnv(t)
	status, out := callJSON(t, local.handler, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": "bob-password1",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("register: status=%d body=%v", status, out)
	}
	localInbox := local.url + "/users/bob/inbox"

	// Original author actor (origin server).
	var authorSrv *httptest.Server
	authorSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/carol" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/activity+json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":                authorSrv.URL + "/users/carol",
			"type":              "Person",
			"preferredUsername": "carol",
			"name":              "Carol",
			"inbox":             authorSrv.URL + "/users/carol/inbox",
		})
	}))
	defer authorSrv.Close()
	authorID := authorSrv.URL + "/users/carol"

	// Relay actor with its own signing key.
	relayPriv, relayPub, err := apub.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	var relaySrv *httptest.Server
	relaySrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/actor":
			w.Header().Set("Content-Type", "application/activity+json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                relaySrv.URL + "/actor",
				"type":              "Group",
				"preferredUsername": "relay",
				"inbox":             relaySrv.URL + "/inbox",
				"publicKey": map[string]any{
					"id": relaySrv.URL + "/actor#main-key", "owner": relaySrv.URL + "/actor", "publicKeyPem": relayPub,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/inbox":
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer relaySrv.Close()
	relayID := relaySrv.URL + "/actor"
	if err := local.store.AddRelay(&model.Relay{
		ID: "urn:knotia:relay:test", Protocol: model.ProtocolActivityPub,
		URL: relayID, Enabled: true, CreatedAt: local.now,
	}); err != nil {
		t.Fatalf("AddRelay: %v", err)
	}

	// The relay forwards the original Create unchanged but signs the HTTP
	// request with the relay actor's key.
	note := map[string]any{
		"id":           authorID + "/notes/1",
		"type":         "Note",
		"attributedTo": authorID,
		"content":      "<p>relayed hello</p>",
		"published":    local.now.Format("2006-01-02T15:04:05Z"),
		"to":           []string{apub.PublicCollection},
	}
	create := map[string]any{
		"id":     relayID + "/forwarded-1",
		"type":   "Create",
		"actor":  authorID,
		"object": note,
		"to":     []string{apub.PublicCollection},
	}
	body := mustJSON(t, create)
	req, err := http.NewRequest(http.MethodPost, localInbox, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/activity+json")
	if err := apub.SignRequest(req, body, relayID+"#main-key", relayPriv, local.now); err != nil {
		t.Fatalf("SignRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST inbox: %v", err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("forwarded Create status=%d body=%s", resp.StatusCode, respBody)
	}
	posts := local.store.ListTimeline(0, model.ProtocolActivityPub)
	if len(posts) != 1 || posts[0].Content != "relayed hello" || posts[0].Author.ID != authorID {
		t.Errorf("forwarded posts = %+v", posts)
	}
}
