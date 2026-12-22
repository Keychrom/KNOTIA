package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func relayProtocolAllowed(p model.Protocol) bool {
	for _, allowed := range model.RelayProtocols() {
		if p == allowed {
			return true
		}
	}
	return false
}

func validateRelayURL(protocol model.Protocol, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", newInvalidInput("relay URL is required")
	}
	if utf8.RuneCountInString(raw) > 500 {
		return "", newInvalidInput("relay URL is too long (max 500 characters)")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", newInvalidInput("relay URL is not a valid URL")
	}
	switch protocol {
	case model.ProtocolNostr:
		if u.Scheme != "ws" && u.Scheme != "wss" {
			return "", newInvalidInput("Nostr relay URL must use ws:// or wss://")
		}
		return raw, nil
	case model.ProtocolActivityPub:
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", newInvalidInput("ActivityPub relay inbox URL must use http:// or https://")
		}
		return raw, nil
	case model.ProtocolATProto:
		if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ws" && u.Scheme != "wss" {
			return "", newInvalidInput("AT Protocol URL must use http://, https://, ws:// or wss://")
		}
		if u.Scheme == "ws" || u.Scheme == "wss" {
			return raw, nil
		}
		return strings.TrimRight(raw, "/"), nil
	case model.ProtocolConcrnt:
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", newInvalidInput("Concrnt server URL must use http:// or https://")
		}
		return strings.TrimRight(raw, "/"), nil
	case model.ProtocolMatrix:
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", newInvalidInput("Matrix homeserver URL must use http:// or https://")
		}
		return strings.TrimRight(raw, "/"), nil
	default:
		return "", newInvalidInput("protocol must be activitypub, nostr, atproto, concrnt or matrix")
	}
}

func (s *Server) applyRelayHooks(protocol model.Protocol) {
	relays := s.store.ListRelays(protocol)
	switch protocol {
	case model.ProtocolNostr:
		if s.relayHooks.Nostr != nil {
			s.relayHooks.Nostr(relays)
		}
	case model.ProtocolActivityPub:
		if s.relayHooks.ActivityPub != nil {
			s.relayHooks.ActivityPub(relays)
		}
	case model.ProtocolATProto:
		if s.relayHooks.ATProto != nil {
			s.relayHooks.ATProto(relays)
		}
	case model.ProtocolConcrnt:
		if s.relayHooks.Concrnt != nil {
			s.relayHooks.Concrnt(relays)
		}
	case model.ProtocolMatrix:
		if s.relayHooks.Matrix != nil {
			s.relayHooks.Matrix(relays)
		}
	}
}

func (s *Server) handleAdminListRelays(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	relays := s.store.ListRelays("")
	writeJSON(w, http.StatusOK, map[string]any{"relays": relays, "count": len(relays)})
}

func (s *Server) handleAdminAddRelay(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Protocol string `json:"protocol"`
		URL      string `json:"url"`
		Label    string `json:"label"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol)))
	if !relayProtocolAllowed(protocol) {
		s.writeError(w, newInvalidInput("protocol must be activitypub, nostr, atproto, concrnt or matrix"))
		return
	}
	relayURL, err := validateRelayURL(protocol, req.URL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	label := strings.TrimSpace(req.Label)
	if utf8.RuneCountInString(label) > 60 {
		s.writeError(w, newInvalidInput("label is too long (max 60 characters)"))
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	relay := &model.Relay{
		ID:        model.NewID("relay"),
		Protocol:  protocol,
		URL:       relayURL,
		Label:     label,
		Enabled:   enabled,
		CreatedAt: s.clock().UTC(),
	}
	if err := s.store.AddRelay(relay); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", "this relay is already configured for the protocol"))
			return
		}
		s.writeError(w, err)
		return
	}
	s.audit(current, "relay.add", "relay", relay.ID, string(protocol)+" "+relay.URL)
	s.applyRelayHooks(protocol)
	s.hub.publish("refresh", map[string]any{"topic": "relays"})
	writeJSON(w, http.StatusCreated, map[string]any{"relay": relay})
}

func (s *Server) handleAdminUpdateRelay(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Enabled == nil {
		s.writeError(w, newInvalidInput("enabled is required"))
		return
	}
	relay, err := s.store.SetRelayEnabled(r.PathValue("id"), *req.Enabled)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "relay.update", "relay", relay.ID, "enabled="+boolString(*req.Enabled))
	s.applyRelayHooks(relay.Protocol)
	s.hub.publish("refresh", map[string]any{"topic": "relays"})
	writeJSON(w, http.StatusOK, map[string]any{"relay": relay})
}

func (s *Server) handleAdminDeleteRelay(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	relay, err := s.store.GetRelay(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.DeleteRelay(relay.ID); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "relay.delete", "relay", relay.ID, string(relay.Protocol)+" "+relay.URL)
	s.applyRelayHooks(relay.Protocol)
	s.hub.publish("refresh", map[string]any{"topic": "relays"})
	w.WriteHeader(http.StatusNoContent)
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
