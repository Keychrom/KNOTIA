package api

import (
	"fmt"
	"net/http"
	"strings"

	pluginpkg "github.com/knotia-project/knotia/adapters/plugin"
	"github.com/knotia-project/knotia/server/interop"
)

// PluginManager exposes the runtime external adapter plugin catalog
// (implemented by server/plugins.Manager).
type PluginManager interface {
	Path() string
	Configs() []pluginpkg.Config
	Save(configs []pluginpkg.Config) error
}

// SetPluginManager enables admin management of external adapter plugins.
func (s *Server) SetPluginManager(m PluginManager) {
	s.pluginManager = m
}

type pluginConfigView struct {
	Protocol       string `json:"protocol"`
	DisplayName    string `json:"display_name,omitempty"`
	BaseURL        string `json:"base_url"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	TokenSet       bool   `json:"token_set"`
}

func pluginConfigViews(configs []pluginpkg.Config) []pluginConfigView {
	out := make([]pluginConfigView, 0, len(configs))
	for _, cfg := range configs {
		out = append(out, pluginConfigView{
			Protocol: cfg.Protocol, DisplayName: cfg.DisplayName, BaseURL: cfg.BaseURL,
			TimeoutSeconds: cfg.TimeoutSeconds, TokenSet: strings.TrimSpace(cfg.Token) != "",
		})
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
		writeJSON(w, http.StatusOK, map[string]any{"path": "", "plugins": []pluginConfigView{}, "count": 0})
		return
	}
	configs := s.pluginManager.Configs()
	writeJSON(w, http.StatusOK, map[string]any{
		"path": s.pluginManager.Path(), "plugins": pluginConfigViews(configs), "count": len(configs),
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
			Protocol       string `json:"protocol"`
			DisplayName    string `json:"display_name"`
			BaseURL        string `json:"base_url"`
			Token          string `json:"token"`
			ClearToken     bool   `json:"clear_token"`
			TimeoutSeconds int    `json:"timeout_seconds"`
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
			Protocol:       strings.ToLower(strings.TrimSpace(p.Protocol)),
			DisplayName:    strings.TrimSpace(p.DisplayName),
			BaseURL:        strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"),
			TimeoutSeconds: p.TimeoutSeconds,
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
	writeJSON(w, http.StatusOK, map[string]any{
		"path": s.pluginManager.Path(), "plugins": pluginConfigViews(configs), "count": len(configs),
	})
}
