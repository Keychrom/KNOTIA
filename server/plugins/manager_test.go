package plugins_test

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/plugins"
)

func TestPluginManagerLoadSaveAndSwap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "var", "adapter-plugins.json")
	reg := adapter.NewRegistry(activitypub.New())
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := plugins.NewManager(reg, path, []model.Protocol{model.ProtocolActivityPub}, logger)

	// Missing file means no plugins configured.
	if err := mgr.LoadInitial(); err != nil {
		t.Fatalf("LoadInitial missing file: %v", err)
	}
	if len(mgr.Configs()) != 0 {
		t.Fatalf("initial configs = %v", mgr.Configs())
	}
	changes := 0
	mgr.SetOnChange(func() { changes++ })

	cfg := plugin.Config{
		Protocol: "custom", DisplayName: "Custom", BaseURL: "https://plugin.example/api", Token: "secret", TimeoutSeconds: 20,
		AllowedCapabilities: []string{"fetch_profile"}, MaxRequestsPerMinute: 30,
	}
	if err := mgr.Save([]plugin.Config{cfg}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if changes != 1 {
		t.Errorf("onChange calls = %d, want 1", changes)
	}
	if _, ok := reg.Get(model.Protocol("custom")); !ok {
		t.Errorf("plugin adapter was not registered")
	}
	if got := mgr.Configs(); len(got) != 1 || got[0].Token != "secret" || got[0].Protocol != "custom" {
		t.Errorf("configs = %+v", got)
	}
	if raw, err := os.ReadFile(path); err != nil || len(raw) == 0 {
		t.Errorf("plugin config file not written: %v", err)
	}
	if statuses := mgr.Statuses(); statuses["custom"].State != "healthy" || statuses["custom"].MaxRequestsPerMinute != 30 {
		t.Errorf("plugin status = %+v", statuses["custom"])
	}
	if got := mgr.Configs()[0]; len(got.AllowedCapabilities) != 1 || got.MaxRequestsPerMinute != 30 {
		t.Errorf("sandbox config not preserved: %+v", got)
	}

	// Built-in protocol collision is rejected without changing live state.
	if err := mgr.Save([]plugin.Config{{Protocol: "activitypub", BaseURL: "https://x.example"}}); err == nil {
		t.Errorf("built-in protocol collision should fail")
	}
	if _, ok := reg.Get(model.Protocol("custom")); !ok {
		t.Errorf("failed save should keep existing plugin adapter")
	}
	// Invalid plugin URL fails validation.
	if err := mgr.Save([]plugin.Config{{Protocol: "bad", BaseURL: "ftp://x"}}); err == nil {
		t.Errorf("invalid plugin base_url should fail")
	}

	// Replacing config removes old plugin protocol and registers the new one.
	if err := mgr.Save([]plugin.Config{{Protocol: "other", BaseURL: "https://other.example"}}); err != nil {
		t.Fatalf("Save replacement: %v", err)
	}
	if _, ok := reg.Get(model.Protocol("custom")); ok {
		t.Errorf("old plugin protocol should be unregistered")
	}
	if _, ok := reg.Get(model.Protocol("other")); !ok {
		t.Errorf("new plugin protocol should be registered")
	}
	if changes != 2 {
		t.Errorf("onChange calls = %d, want 2", changes)
	}

	// A fresh manager reloads persisted configs.
	reg2 := adapter.NewRegistry(activitypub.New())
	mgr2 := plugins.NewManager(reg2, path, []model.Protocol{model.ProtocolActivityPub}, logger)
	if err := mgr2.LoadInitial(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := mgr2.Configs(); len(got) != 1 || got[0].Protocol != "other" {
		t.Errorf("reloaded configs = %+v", got)
	}
}
