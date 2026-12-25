// Package plugins manages external HTTP adapter plugins at runtime: loading
// the configuration file, swapping plugin adapters in the live registry and
// persisting admin changes atomically.
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

// Manager owns the plugin configuration file and live plugin adapters.
type Manager struct {
	mu        sync.Mutex
	path      string
	registry  *adapter.Registry
	protected map[model.Protocol]bool
	active    map[model.Protocol]bool
	configs   []plugin.Config
	logger    *slog.Logger
	onChange  func()
}

// NewManager creates a plugin manager. path is the configuration file path;
// protected lists built-in protocols that plugins may not override.
func NewManager(registry *adapter.Registry, path string, protected []model.Protocol, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	prot := make(map[model.Protocol]bool, len(protected))
	for _, p := range protected {
		prot[p] = true
	}
	return &Manager{
		path:      filepath.Clean(path),
		registry:  registry,
		protected: prot,
		active:    make(map[model.Protocol]bool),
		configs:   make([]plugin.Config, 0),
		logger:    logger,
	}
}

// Path returns the effective plugin configuration file path.
func (m *Manager) Path() string { return m.path }

// Configs returns a copy of the currently active plugin configs (tokens included).
func (m *Manager) Configs() []plugin.Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]plugin.Config, len(m.configs))
	copy(out, m.configs)
	return out
}

// ActiveProtocols returns the protocols currently registered by plugins.
func (m *Manager) ActiveProtocols() []model.Protocol {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.Protocol, 0, len(m.active))
	for p := range m.active {
		out = append(out, p)
	}
	return out
}

type sandboxStatusProvider interface {
	SandboxStatus() plugin.Status
}

type sandboxResetter interface {
	ResetSandbox()
}

type connectionTester interface {
	TestConnection(ctx context.Context) plugin.TestResult
}

// Statuses returns sandbox/health snapshots for currently registered plugins,
// keyed by lower-case protocol.
func (m *Manager) Statuses() map[string]plugin.Status {
	m.mu.Lock()
	protocols := make([]model.Protocol, 0, len(m.active))
	for p := range m.active {
		protocols = append(protocols, p)
	}
	m.mu.Unlock()
	out := make(map[string]plugin.Status, len(protocols))
	for _, p := range protocols {
		ad, ok := m.registry.Get(p)
		if !ok {
			continue
		}
		if sp, ok := ad.(sandboxStatusProvider); ok {
			out[strings.ToLower(string(p))] = sp.SandboxStatus()
		}
	}
	return out
}

// Reset clears a plugin's circuit breaker, failure counters and capability
// cache so an operator can retry after fixing the external service.
func (m *Manager) Reset(protocol string) error {
	key := model.Protocol(strings.ToLower(strings.TrimSpace(protocol)))
	ad, ok := m.registry.Get(key)
	if !ok {
		return fmt.Errorf("plugin %s is not registered", strings.TrimSpace(protocol))
	}
	resetter, ok := ad.(sandboxResetter)
	if !ok {
		return fmt.Errorf("plugin %s does not expose sandbox controls", key)
	}
	resetter.ResetSandbox()
	return nil
}

// Test performs an operator-triggered connectivity check against the
// registered plugin for protocol. It reports an error only when the plugin is
// missing or cannot be tested; connectivity failures are returned in the
// result with OK=false.
func (m *Manager) Test(ctx context.Context, protocol string) (plugin.TestResult, error) {
	key := model.Protocol(strings.ToLower(strings.TrimSpace(protocol)))
	ad, ok := m.registry.Get(key)
	if !ok {
		return plugin.TestResult{}, fmt.Errorf("plugin %s is not registered", strings.TrimSpace(protocol))
	}
	tester, ok := ad.(connectionTester)
	if !ok {
		return plugin.TestResult{}, fmt.Errorf("plugin %s does not support connectivity tests", key)
	}
	return tester.TestConnection(ctx), nil
}

// TestAll performs a connectivity check for every configured plugin, in
// configuration order. Individual failures are reported inside each outcome.
func (m *Manager) TestAll(ctx context.Context) []plugin.TestOutcome {
	configs := m.Configs()
	out := make([]plugin.TestOutcome, 0, len(configs))
	for _, cfg := range configs {
		protocol := strings.ToLower(strings.TrimSpace(cfg.Protocol))
		outcome := plugin.TestOutcome{Protocol: protocol, DisplayName: cfg.DisplayName}
		res, err := m.Test(ctx, protocol)
		if err != nil {
			outcome.Error = err.Error()
			out = append(out, outcome)
			continue
		}
		outcome.OK = res.OK
		outcome.LatencyMS = res.LatencyMS
		outcome.Error = res.Error
		outcome.Capabilities = res.Capabilities
		outcome.Status = res.Status
		if res.DisplayName != "" {
			outcome.DisplayName = res.DisplayName
		}
		out = append(out, outcome)
	}
	return out
}

// SetOnChange registers a callback invoked after a successful reload/save.
func (m *Manager) SetOnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

// LoadInitial loads plugins from the configuration file if it exists. A
// missing file means no plugins configured.
func (m *Manager) LoadInitial() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := os.ReadFile(m.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("plugins: read config %s: %w", m.path, err)
	}
	var file plugin.ConfigFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("plugins: decode config %s: %w", m.path, err)
	}
	adapters, err := plugin.Build(file.Plugins)
	if err != nil {
		return err
	}
	for _, a := range adapters {
		if m.protected[a.Protocol()] {
			return fmt.Errorf("plugin protocol %q conflicts with a built-in adapter", a.Protocol())
		}
	}
	for p := range m.active {
		m.registry.Unregister(p)
	}
	m.active = make(map[model.Protocol]bool, len(adapters))
	for _, a := range adapters {
		m.registry.Register(a)
		m.active[a.Protocol()] = true
	}
	m.configs = append([]plugin.Config(nil), file.Plugins...)
	return nil
}

// Save validates configs, persists them atomically and swaps the live plugin
// adapters in the registry. On any validation/write error the live state is
// left unchanged.
func (m *Manager) Save(configs []plugin.Config) error {
	adapters, err := plugin.Build(configs)
	if err != nil {
		return err
	}
	for _, a := range adapters {
		if m.protected[a.Protocol()] {
			return fmt.Errorf("plugin protocol %q conflicts with a built-in adapter", a.Protocol())
		}
	}
	raw, err := json.MarshalIndent(plugin.ConfigFile{Plugins: configs}, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	m.mu.Lock()
	if dir := filepath.Dir(m.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("plugins: create config directory: %w", err)
		}
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("plugins: write config: %w", err)
	}
	if err := os.Rename(tmp, m.path); err != nil {
		_ = os.Remove(tmp)
		m.mu.Unlock()
		return fmt.Errorf("plugins: save config: %w", err)
	}
	for p := range m.active {
		m.registry.Unregister(p)
	}
	m.active = make(map[model.Protocol]bool, len(adapters))
	for _, a := range adapters {
		m.registry.Register(a)
		m.active[a.Protocol()] = true
	}
	m.configs = append([]plugin.Config(nil), configs...)
	onChange := m.onChange
	m.mu.Unlock()
	m.logger.Info("adapter plugins updated", "count", len(configs), "path", m.path)
	if onChange != nil {
		onChange()
	}
	return nil
}
