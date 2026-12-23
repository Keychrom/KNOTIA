package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

func TestPluginAdapterEndToEnd(t *testing.T) {
	var mu sync.Mutex
	published := []string{}
	deleted := []string{}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"display_name": "Custom Plugin Net",
				"supports": map[string]string{
					"fetch_profile": "full", "fetch_post": "full", "publish": "full", "like": "partial", "delete": "full",
				},
				"visibilities": []string{"public"},
			})
		case "/verify_proof":
			var in struct {
				Identifier string `json:"identifier"`
				Proof      struct {
					Signature string `json:"signature"`
				} `json:"proof"`
			}
			_ = json.Unmarshal(body, &in)
			_ = json.NewEncoder(w).Encode(map[string]any{"verified": in.Identifier == "alice@custom.example" && in.Proof.Signature == "ok"})
		case "/publish":
			var in struct {
				Content string `json:"content"`
			}
			_ = json.Unmarshal(body, &in)
			mu.Lock()
			published = append(published, in.Content)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"object_id": "plugin:post:1", "delivered": true})
		case "/delete":
			var in struct {
				Target struct {
					Identifier string `json:"identifier"`
				} `json:"target"`
			}
			_ = json.Unmarshal(body, &in)
			mu.Lock()
			deleted = append(deleted, in.Target.Identifier)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"object_id": in.Target.Identifier, "delivered": true})
		case "/fetch_post":
			var in struct {
				ObjectID string `json:"object_id"`
			}
			_ = json.Unmarshal(body, &in)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object_id": in.ObjectID, "content": "Hello from external plugin",
				"author":     map[string]any{"id": "custom:bob", "handle": "@bob@custom.example", "display_name": "Bob"},
				"visibility": "public", "created_at": time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC).Format(time.RFC3339),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	plug, err := plugin.New(plugin.Config{Protocol: "custom", BaseURL: mock.URL, AllowPrivateNetwork: true})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(plug)
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")

	// Capability matrix includes the plugin protocol.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities status=%d", rec.Code)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"protocol":"custom"`) || !strings.Contains(string(raw), "Custom Plugin Net") {
		t.Errorf("capabilities missing plugin: %s", raw)
	}

	// Link a custom-protocol identity using the plugin's proof verifier.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts/"+aliceID+"/identities", map[string]any{
		"protocol": "custom", "identifier": "alice@custom.example",
		"proof": map[string]any{"method": "plugin", "signature": "ok"},
	}, aliceToken)
	if rec.Code != http.StatusCreated || out["verified"] != true || out["protocol"] != "custom" {
		t.Fatalf("link plugin identity: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Publishing fans out to the verified plugin identity.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Hello plugin world", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	deliveries, _ := out["deliveries"].([]any)
	found := false
	for _, raw := range deliveries {
		d := raw.(map[string]any)
		if d["protocol"] == "custom" && d["status"] == "delivered" && d["remote_object_id"] == "plugin:post:1" {
			found = true
		}
	}
	if !found {
		t.Errorf("plugin delivery missing: %s", rec.Body.String())
	}
	mu.Lock()
	if len(published) != 1 || published[0] != "Hello plugin world" {
		t.Errorf("plugin received publishes = %v", published)
	}
	mu.Unlock()

	// Deleting the native post propagates deletion to the plugin adapter.
	postID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"?results=1", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete post with plugin: status=%d body=%s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	if len(deleted) != 1 || deleted[0] != "plugin:post:1" {
		t.Errorf("plugin received deletes = %v, want [plugin:post:1]", deleted)
	}
	mu.Unlock()
	var pluginDeleteDelivered bool
	for _, raw := range out["deliveries"].([]any) {
		d := raw.(map[string]any)
		if d["protocol"] == "custom" && d["capability"] == "delete" && d["status"] == "delivered" {
			pluginDeleteDelivered = true
		}
	}
	if !pluginDeleteDelivered {
		t.Errorf("plugin delete delivery missing: %s", rec.Body.String())
	}

	// On-demand remote post fetch via the plugin adapter preserves provenance.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/remote/post?protocol=custom&id=obj-42", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("remote plugin post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	if post["content"] != "Hello from external plugin" || post["source"].(map[string]any)["protocol"] != "custom" {
		t.Errorf("remote plugin post = %v", post)
	}
	if post["id"] == "" || !strings.HasPrefix(post["id"].(string), "urn:knotia:object:") {
		t.Errorf("remote plugin post id = %v", post["id"])
	}

	// Timeline protocol filter accepts registered plugin protocols.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/timeline?protocol=custom", nil)
	if rec.Code != http.StatusOK {
		t.Errorf("timeline protocol=custom status=%d, want 200", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/timeline?protocol=nope", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("timeline protocol=nope status=%d, want 400", rec.Code)
	}
}
