package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	pluginpkg "github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/interop"
)

// PluginManager exposes the runtime external adapter plugin catalog
// (implemented by server/plugins.Manager).
type PluginManager interface {
	Path() string
	Configs() []pluginpkg.Config
	Save(configs []pluginpkg.Config) error
	Statuses() map[string]pluginpkg.Status
	Reset(protocol string) error
}

// PluginTester is an optional interface implemented by plugin managers that
// support operator-triggered connectivity checks.
type PluginTester interface {
	Test(ctx context.Context, protocol string) (pluginpkg.TestResult, error)
}

// PluginBatchTester is an optional interface for running connectivity checks
// across every configured plugin in one request.
type PluginBatchTester interface {
	TestAll(ctx context.Context) []pluginpkg.TestOutcome
}

type pluginHealthSummary struct {
	Total      int   `json:"total"`
	Healthy    int   `json:"healthy"`
	Degraded   int   `json:"degraded"`
	Suspended  int   `json:"suspended"`
	Unknown    int   `json:"unknown"`
	Requests   int64 `json:"requests"`
	Successful int64 `json:"successful"`
	Failures   int64 `json:"failures"`
}

func summarizePluginHealth(configs []pluginpkg.Config, statuses map[string]pluginpkg.Status) pluginHealthSummary {
	summary := pluginHealthSummary{Total: len(configs)}
	for _, cfg := range configs {
		st, ok := statuses[strings.ToLower(cfg.Protocol)]
		if !ok {
			summary.Unknown++
			continue
		}
		switch st.State {
		case "healthy":
			summary.Healthy++
		case "degraded":
			summary.Degraded++
		case "suspended":
			summary.Suspended++
		default:
			summary.Unknown++
		}
		summary.Requests += st.Requests
		summary.Failures += st.Failures
	}
	if summary.Requests > summary.Failures {
		summary.Successful = summary.Requests - summary.Failures
	}
	return summary
}

// SetPluginManager enables admin management of external adapter plugins.
func (s *Server) SetPluginManager(m PluginManager) {
	s.pluginManager = m
}

type pluginConfigView struct {
	Protocol             string            `json:"protocol"`
	DisplayName          string            `json:"display_name,omitempty"`
	BaseURL              string            `json:"base_url"`
	TimeoutSeconds       int               `json:"timeout_seconds,omitempty"`
	TokenSet             bool              `json:"token_set"`
	AllowPrivateNetwork  bool              `json:"allow_private_network,omitempty"`
	AllowedCapabilities  []string          `json:"allowed_capabilities,omitempty"`
	MaxRequestsPerMinute int               `json:"max_requests_per_minute,omitempty"`
	Status               *pluginpkg.Status `json:"status,omitempty"`
}

func pluginConfigViews(configs []pluginpkg.Config, statuses map[string]pluginpkg.Status) []pluginConfigView {
	out := make([]pluginConfigView, 0, len(configs))
	for _, cfg := range configs {
		view := pluginConfigView{
			Protocol: cfg.Protocol, DisplayName: cfg.DisplayName, BaseURL: cfg.BaseURL,
			TimeoutSeconds: cfg.TimeoutSeconds, TokenSet: strings.TrimSpace(cfg.Token) != "",
			AllowPrivateNetwork:  cfg.AllowPrivateNetwork,
			AllowedCapabilities:  append([]string(nil), cfg.AllowedCapabilities...),
			MaxRequestsPerMinute: cfg.MaxRequestsPerMinute,
		}
		if statuses != nil {
			if st, ok := statuses[strings.ToLower(cfg.Protocol)]; ok {
				cp := st
				view.Status = &cp
			}
		}
		out = append(out, view)
	}
	return out
}

// handleAdminListPlugins returns the external adapter plugin definitions with
// tokens masked (token_set only).
func (s *Server) handleAdminListPlugins(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.pluginManager == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"path": "", "plugins": []pluginConfigView{}, "count": 0,
			"summary": pluginHealthSummary{},
		})
		return
	}
	configs := s.pluginManager.Configs()
	statuses := s.pluginManager.Statuses()
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    s.pluginManager.Path(),
		"plugins": pluginConfigViews(configs, statuses),
		"count":   len(configs),
		"summary": summarizePluginHealth(configs, statuses),
	})
}

// handleAdminUpdatePlugins validates and persists plugin configs, then swaps
// the live adapter registry without restarting KNOTIA.
func (s *Server) handleAdminUpdatePlugins(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.pluginManager == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager is not configured"))
		return
	}
	var req struct {
		Plugins []struct {
			Protocol             string   `json:"protocol"`
			DisplayName          string   `json:"display_name"`
			BaseURL              string   `json:"base_url"`
			Token                string   `json:"token"`
			ClearToken           bool     `json:"clear_token"`
			TimeoutSeconds       int      `json:"timeout_seconds"`
			AllowPrivateNetwork  bool     `json:"allow_private_network"`
			AllowedCapabilities  []string `json:"allowed_capabilities"`
			MaxRequestsPerMinute int      `json:"max_requests_per_minute"`
		} `json:"plugins"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(req.Plugins) > 50 {
		s.writeError(w, newInvalidInput("too many plugins (max 50)"))
		return
	}
	existing := make(map[string]pluginpkg.Config)
	for _, cfg := range s.pluginManager.Configs() {
		existing[strings.ToLower(strings.TrimSpace(cfg.Protocol))] = cfg
	}
	configs := make([]pluginpkg.Config, 0, len(req.Plugins))
	for i, p := range req.Plugins {
		cfg := pluginpkg.Config{
			Protocol:             strings.ToLower(strings.TrimSpace(p.Protocol)),
			DisplayName:          strings.TrimSpace(p.DisplayName),
			BaseURL:              strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"),
			TimeoutSeconds:       p.TimeoutSeconds,
			AllowPrivateNetwork:  p.AllowPrivateNetwork,
			MaxRequestsPerMinute: p.MaxRequestsPerMinute,
		}
		for _, rawCap := range p.AllowedCapabilities {
			if capName := strings.ToLower(strings.TrimSpace(rawCap)); capName != "" {
				cfg.AllowedCapabilities = append(cfg.AllowedCapabilities, capName)
			}
		}
		token := strings.TrimSpace(p.Token)
		if p.ClearToken {
			token = ""
		} else if token == "" {
			token = strings.TrimSpace(existing[cfg.Protocol].Token)
		}
		cfg.Token = token
		if cfg.Protocol == "" || cfg.BaseURL == "" {
			s.writeError(w, fmt.Errorf("%w: plugin %d requires protocol and base_url", interop.ErrInvalidInput, i))
			return
		}
		configs = append(configs, cfg)
	}
	if err := s.pluginManager.Save(configs); err != nil {
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	s.audit(current, "plugins.update", "plugins", s.pluginManager.Path(), fmt.Sprintf("%d plugins", len(configs)))
	s.hub.publish("refresh", map[string]any{"topic": "plugins"})
	statuses := s.pluginManager.Statuses()
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    s.pluginManager.Path(),
		"plugins": pluginConfigViews(configs, statuses),
		"count":   len(configs),
		"summary": summarizePluginHealth(configs, statuses),
	})
}

// handleAdminResetPlugin clears a plugin's circuit breaker and cached
// capabilities after the operator fixes the external service.
func (s *Server) handleAdminResetPlugin(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.pluginManager == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager is not configured"))
		return
	}
	protocol := strings.ToLower(strings.TrimSpace(r.PathValue("protocol")))
	if err := s.pluginManager.Reset(protocol); err != nil {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", err.Error()))
		return
	}
	s.audit(current, "plugins.reset", "plugins", protocol, "sandbox reset")
	s.hub.publish("refresh", map[string]any{"topic": "plugins"})
	statuses := s.pluginManager.Statuses()
	var status *pluginpkg.Status
	if st, ok := statuses[protocol]; ok {
		cp := st
		status = &cp
	}
	writeJSON(w, http.StatusOK, map[string]any{"protocol": protocol, "reset": true, "status": status})
}

// handleAdminTestPlugin performs a live connectivity probe against a
// registered plugin and records the outcome in its sandbox health counters.
func (s *Server) handleAdminTestPlugin(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.pluginManager == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager is not configured"))
		return
	}
	tester, ok := s.pluginManager.(PluginTester)
	if !ok {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager does not support connectivity tests"))
		return
	}
	protocol := strings.ToLower(strings.TrimSpace(r.PathValue("protocol")))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := tester.Test(ctx, protocol)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", err.Error()))
		return
	}
	detail := "ok"
	if res.OK {
		detail = fmt.Sprintf("ok %dms", res.LatencyMS)
	} else {
		detail = "failed: " + res.Error
	}
	s.audit(current, "plugins.test", "plugins", protocol, detail)
	s.hub.publish("refresh", map[string]any{"topic": "plugins"})
	writeJSON(w, http.StatusOK, map[string]any{
		"protocol": protocol, "ok": res.OK, "result": res, "status": res.Status,
	})
}

// handleAdminTestPlugins runs a connectivity probe for every configured plugin
// and returns per-plugin outcomes plus success/failure counts.
func (s *Server) handleAdminTestPlugins(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.pluginManager == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager is not configured"))
		return
	}
	tester, ok := s.pluginManager.(PluginBatchTester)
	if !ok {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "plugin manager does not support batch connectivity tests"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	results := tester.TestAll(ctx)
	if results == nil {
		results = []pluginpkg.TestOutcome{}
	}
	okCount, failedCount := 0, 0
	for _, res := range results {
		if res.OK {
			okCount++
		} else {
			failedCount++
		}
	}
	s.audit(current, "plugins.test_all", "plugins", s.pluginManager.Path(),
		fmt.Sprintf("ok=%d failed=%d", okCount, failedCount))
	s.hub.publish("refresh", map[string]any{"topic": "plugins"})
	writeJSON(w, http.StatusOK, map[string]any{
		"results":      results,
		"count":        len(results),
		"ok_count":     okCount,
		"failed_count": failedCount,
		"tested_at":    s.clock().UTC(),
	})
}
