package plugin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func TestSandboxBlocksPrivateNetworkByDefault(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(adapter.CapabilitySet{
			DisplayName: "Local", Supports: map[adapter.Capability]adapter.SupportLevel{adapter.CapFetchProfile: adapter.SupportFull},
			Visibilities: []model.Visibility{model.VisibilityPublic},
		})
	}))
	defer srv.Close()

	blocked, err := plugin.New(plugin.Config{Protocol: "local", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	if _, err := blocked.Capabilities(context.Background()); err == nil || !strings.Contains(err.Error(), "refusing private or local address") {
		t.Fatalf("private block error = %v", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Errorf("blocked plugin still reached local server")
	}

	allowed, err := plugin.New(plugin.Config{Protocol: "local", BaseURL: srv.URL, AllowPrivateNetwork: true})
	if err != nil {
		t.Fatalf("plugin.New allow private: %v", err)
	}
	if _, err := allowed.Capabilities(context.Background()); err != nil {
		t.Fatalf("allowed local plugin failed: %v", err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Errorf("allowed plugin hits = %d, want 1", hits)
	}
}

func TestSandboxCapabilityAllowlist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"display_name": "Allowlisted",
			"supports": map[string]string{
				"fetch_profile": "full", "publish": "full", "like": "full", "delete": "full",
			},
			"visibilities": []string{"public"},
		})
	}))
	defer srv.Close()

	ad, err := plugin.New(plugin.Config{
		Protocol: "custom", BaseURL: srv.URL, AllowPrivateNetwork: true,
		AllowedCapabilities: []string{"fetch_profile", "delete"},
	})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	set, err := ad.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if set.Level(adapter.CapFetchProfile) != adapter.SupportFull || set.Level(adapter.CapDelete) != adapter.SupportFull {
		t.Errorf("allowed capabilities = %+v", set.Supports)
	}
	if set.Level(adapter.CapPublish) != adapter.SupportUnsupported || set.Level(adapter.CapLike) != adapter.SupportUnsupported {
		t.Errorf("disallowed capabilities were not clamped: %+v", set.Supports)
	}
	if !strings.Contains(set.Notes[adapter.CapPublish], "allowlist") {
		t.Errorf("publish note = %q", set.Notes[adapter.CapPublish])
	}
	if _, err := plugin.New(plugin.Config{Protocol: "badcap", BaseURL: srv.URL, AllowedCapabilities: []string{"not_a_capability"}}); err == nil {
		t.Errorf("unknown capability in allowlist should fail validation")
	}
}

func TestSandboxRateLimitAndReset(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"protocol": "custom", "id": "custom:alice", "handle": "@alice@custom.example",
		})
	}))
	defer srv.Close()

	ad, err := plugin.New(plugin.Config{
		Protocol: "custom", BaseURL: srv.URL, AllowPrivateNetwork: true, MaxRequestsPerMinute: 2,
	})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := ad.FetchProfile(ctx, "alice"); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := ad.FetchProfile(ctx, "alice"); err == nil || !strings.Contains(err.Error(), "rate limit exceeded") {
		t.Fatalf("third request error = %v, want rate limit", err)
	}
	if atomic.LoadInt32(&hits) != 2 {
		t.Errorf("server hits = %d, want 2 (third blocked)", hits)
	}
	st := ad.SandboxStatus()
	if st.Requests != 2 || st.MaxRequestsPerMinute != 2 {
		t.Errorf("status = %+v", st)
	}
	ad.ResetSandbox()
	if _, err := ad.FetchProfile(ctx, "alice"); err != nil {
		t.Fatalf("request after reset: %v", err)
	}
	if atomic.LoadInt32(&hits) != 3 {
		t.Errorf("server hits after reset = %d, want 3", hits)
	}
}

func TestSandboxCircuitBreaker(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	ad, err := plugin.New(plugin.Config{Protocol: "custom", BaseURL: srv.URL, AllowPrivateNetwork: true})
	if err != nil {
		t.Fatalf("plugin.New: %v", err)
	}
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := ad.FetchProfile(ctx, "alice"); err == nil {
			t.Fatalf("request %d unexpectedly succeeded", i)
		}
	}
	if _, err := ad.FetchProfile(ctx, "alice"); err == nil || !strings.Contains(err.Error(), "suspended after repeated failures") {
		t.Fatalf("suspended request error = %v", err)
	}
	if atomic.LoadInt32(&hits) != 5 {
		t.Errorf("server hits = %d, want 5 (suspended request blocked)", hits)
	}
	st := ad.SandboxStatus()
	if st.State != "suspended" || st.ConsecutiveFailures != 5 || st.Failures != 5 || st.LastError == "" || st.SuspendedUntil == nil {
		t.Errorf("suspended status = %+v", st)
	}
	ad.ResetSandbox()
	st = ad.SandboxStatus()
	if st.State != "healthy" || st.ConsecutiveFailures != 0 || st.SuspendedUntil != nil {
		t.Errorf("status after reset = %+v", st)
	}
	if _, err := ad.FetchProfile(ctx, "alice"); err == nil {
		t.Fatalf("request after reset should attempt upstream")
	}
	if atomic.LoadInt32(&hits) != 6 {
		t.Errorf("server hits after reset = %d, want 6", hits)
	}
}
