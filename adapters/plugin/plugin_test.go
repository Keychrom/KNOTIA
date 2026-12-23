package plugin_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type pluginMock struct {
	server     *httptest.Server
	mu         sync.Mutex
	ops        []string
	lastAuth   string
	lastBody   []byte
	capability int
}

func newPluginMock(t *testing.T) *pluginMock {
	t.Helper()
	m := &pluginMock{}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.ops = append(m.ops, r.Method+" "+r.URL.Path)
		m.lastAuth = r.Header.Get("Authorization")
		m.lastBody = body
		if r.URL.Path == "/capabilities" {
			m.capability++
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var out any
		switch r.URL.Path {
		case "/capabilities":
			out = map[string]any{
				"protocol":     "ignored-by-config",
				"display_name": "Custom Net",
				"supports":     map[string]string{"fetch_profile": "full", "fetch_post": "full", "publish": "full", "like": "full", "reply": "partial"},
				"visibilities": []string{"public"},
				"notes":        map[string]string{"reply": "replies are partial"},
			}
		case "/fetch_profile":
			out = map[string]any{
				"protocol": "custom", "id": "custom:alice", "handle": "@alice@custom.example",
				"display_name": "Alice", "bio": "Plugin bio", "instance": "custom.example",
			}
		case "/fetch_post":
			var in map[string]string
			_ = json.Unmarshal(body, &in)
			if in["object_id"] == "bad" {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, "boom")
				return
			}
			out = map[string]any{
				"protocol": "custom", "object_id": "obj-1",
				"author":  map[string]any{"protocol": "custom", "id": "custom:alice", "handle": "@alice@custom.example"},
				"content": "Hello from plugin", "visibility": "public",
				"created_at": time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC).Format(time.RFC3339),
			}
		case "/verify_proof":
			var in struct {
				Identifier string      `json:"identifier"`
				Proof      model.Proof `json:"proof"`
			}
			_ = json.Unmarshal(body, &in)
			out = map[string]any{"verified": in.Identifier == "alice@custom.example" && in.Proof.Signature == "good"}
		case "/publish":
			out = map[string]any{"object_id": "pub-1", "delivered": true}
		case "/like", "/follow", "/react", "/repost", "/delete":
			out = map[string]any{"delivered": true, "partial": true, "note": "plugin ok"}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(m.server.Close)
	return m
}

func TestPluginAdapterContract(t *testing.T) {
	mock := newPluginMock(t)
	ad, err := plugin.New(plugin.Config{
		Protocol: "custom", DisplayName: "Custom Network", BaseURL: mock.server.URL + "/", Token: "secret", TimeoutSeconds: 5, AllowPrivateNetwork: true,
	})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	if ad.Protocol() != "custom" {
		t.Errorf("Protocol() = %q", ad.Protocol())
	}

	ctx := context.Background()
	set, err := ad.Capabilities(ctx)
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if set.Protocol != "custom" || set.DisplayName != "Custom Net" || set.Level(adapter.CapPublish) != adapter.SupportFull || set.Level(adapter.CapReply) != adapter.SupportPartial {
		t.Errorf("capabilities = %+v", set)
	}
	if _, err := ad.Capabilities(ctx); err != nil {
		t.Fatalf("Capabilities cached: %v", err)
	}
	mock.mu.Lock()
	if mock.capability != 1 {
		t.Errorf("capabilities endpoint called %d times, want 1 (cached)", mock.capability)
	}
	if mock.lastAuth != "Bearer secret" {
		t.Errorf("Authorization header = %q", mock.lastAuth)
	}
	mock.mu.Unlock()

	profile, err := ad.FetchProfile(ctx, "alice@custom.example")
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.Protocol != "custom" || profile.ID != "custom:alice" || profile.DisplayName != "Alice" {
		t.Errorf("profile = %+v", profile)
	}
	mock.mu.Lock()
	if !strings.Contains(string(mock.lastBody), "alice@custom.example") {
		t.Errorf("FetchProfile request body = %s", mock.lastBody)
	}
	mock.mu.Unlock()

	post, err := ad.FetchPost(ctx, "obj-1")
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Protocol != "custom" || post.ObjectID != "obj-1" || post.Content != "Hello from plugin" || post.Author.Handle != "@alice@custom.example" {
		t.Errorf("post = %+v", post)
	}
	if _, err := ad.FetchPost(ctx, "bad"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("FetchPost error = %v, want HTTP 500", err)
	}

	// Ownership proof verification is delegated to the plugin.
	var verifier adapter.ProofVerifier = ad
	if err := verifier.VerifyOwnership(ctx, "alice@custom.example", model.Proof{Method: "test", Signature: "good"}); err != nil {
		t.Errorf("VerifyOwnership valid proof: %v", err)
	}
	if err := verifier.VerifyOwnership(ctx, "alice@custom.example", model.Proof{Method: "test", Signature: "bad"}); err == nil {
		t.Errorf("VerifyOwnership bad proof succeeded")
	}

	res, err := ad.Publish(ctx, adapter.PublishRequest{
		Actor:   model.Author{Protocol: "custom", ID: "custom:alice", LocalAccountID: "urn:knotia:user:alice"},
		Content: "cross-post", Visibility: model.VisibilityPublic, IdempotencyKey: "urn:knotia:post:1",
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if res.Protocol != "custom" || res.ObjectID != "pub-1" || !res.Delivered {
		t.Errorf("publish result = %+v", res)
	}
	mock.mu.Lock()
	if !strings.Contains(string(mock.lastBody), "cross-post") || !strings.Contains(string(mock.lastBody), "urn:knotia:post:1") {
		t.Errorf("publish request body = %s", mock.lastBody)
	}
	mock.mu.Unlock()

	actor := model.Author{Protocol: "custom", ID: "custom:alice"}
	target := adapter.ExternalRef{Protocol: "custom", Identifier: "custom:bob", Instance: "custom.example"}
	cases := []struct {
		name string
		op   string
		fn   func() (*adapter.DeliveryResult, error)
	}{
		{"follow", "/follow", func() (*adapter.DeliveryResult, error) {
			return ad.Follow(ctx, adapter.FollowRequest{Actor: actor, Target: target})
		}},
		{"like", "/like", func() (*adapter.DeliveryResult, error) {
			return ad.Like(ctx, adapter.LikeRequest{Actor: actor, Target: target})
		}},
		{"react", "/react", func() (*adapter.DeliveryResult, error) {
			return ad.React(ctx, adapter.ReactRequest{Actor: actor, Target: target, Emoji: "🔥"})
		}},
		{"repost", "/repost", func() (*adapter.DeliveryResult, error) {
			return ad.Repost(ctx, adapter.RepostRequest{Actor: actor, Target: target})
		}},
		{"delete", "/delete", func() (*adapter.DeliveryResult, error) {
			return ad.Delete(ctx, adapter.DeleteRequest{Actor: actor, Target: target})
		}},
	}
	for _, tc := range cases {
		res, err := tc.fn()
		if err != nil || !res.Delivered || !res.Partial || res.Note != "plugin ok" || res.Protocol != "custom" {
			t.Errorf("%s result = %+v err=%v", tc.name, res, err)
		}
	}
	mock.mu.Lock()
	joined := strings.Join(mock.ops, ",")
	for _, want := range []string{"POST /publish", "POST /follow", "POST /like", "POST /react", "POST /repost", "POST /delete"} {
		if !strings.Contains(joined, want) {
			t.Errorf("ops %q missing %q", joined, want)
		}
	}
	mock.mu.Unlock()
}

func TestPluginConfigValidationAndResolverIntegration(t *testing.T) {
	bad := []plugin.Config{
		{Protocol: "knotia", BaseURL: "https://x.example"},
		{Protocol: "Bad Name", BaseURL: "https://x.example"},
		{Protocol: "custom", BaseURL: ""},
		{Protocol: "custom", BaseURL: "ftp://x.example"},
		{Protocol: "custom", BaseURL: "https://x.example", TimeoutSeconds: 121},
	}
	for i, cfg := range bad {
		if _, err := plugin.New(cfg); err == nil {
			t.Errorf("bad config #%d accepted: %+v", i, cfg)
		}
	}

	mock := newPluginMock(t)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "plugins.json")
	cfg := map[string]any{"plugins": []map[string]any{
		{"protocol": "custom", "display_name": "Custom", "base_url": mock.server.URL, "token": "t", "allow_private_network": true},
		{"protocol": "other", "base_url": mock.server.URL, "allow_private_network": true},
	}}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	adapters, err := plugin.LoadFile(cfgPath)
	if err != nil || len(adapters) != 2 {
		t.Fatalf("LoadFile: adapters=%d err=%v", len(adapters), err)
	}

	// Duplicate protocols are rejected.
	dupPath := filepath.Join(dir, "dup.json")
	dupData, _ := json.Marshal(map[string]any{"plugins": []map[string]any{
		{"protocol": "custom", "base_url": mock.server.URL},
		{"protocol": "custom", "base_url": mock.server.URL},
	}})
	_ = os.WriteFile(dupPath, dupData, 0o600)
	if _, err := plugin.LoadFile(dupPath); err == nil {
		t.Errorf("duplicate protocol config accepted")
	}
	if _, err := plugin.LoadFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Errorf("missing config file accepted")
	}

	reg := adapter.NewRegistry(adapters...)
	resolver := interop.NewIdentityResolver(reg, "local.test")
	parsed, err := resolver.Parse("custom:alice@custom.example")
	if err != nil {
		t.Fatalf("Parse custom identifier: %v", err)
	}
	if parsed.Protocol != "custom" || parsed.Identifier != "alice@custom.example" {
		t.Errorf("parsed = %+v", parsed)
	}
	profile, err := resolver.FetchProfile(context.Background(), "custom:alice@custom.example")
	if err != nil {
		t.Fatalf("resolver FetchProfile: %v", err)
	}
	if profile.Protocol != "custom" || profile.DisplayName != "Alice" {
		t.Errorf("resolved profile = %+v", profile)
	}
	// Built-in parsing still works with plugin adapters registered.
	if parsed, err := resolver.Parse("npub1qpzry9x8gf2tvdw0s3jn54khce6mua7lc4e6v"); err != nil || parsed.Protocol != model.ProtocolNostr {
		t.Errorf("nostr parse with plugins = %+v err=%v", parsed, err)
	}
}
