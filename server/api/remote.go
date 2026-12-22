package api

import (
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// handleRemoteProfile fetches a remote profile on demand through the
// Identity Resolver and the protocol adapter registry.
func (s *Server) handleRemoteProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	identifier := strings.TrimSpace(r.URL.Query().Get("identifier"))
	if identifier == "" {
		s.writeError(w, newInvalidInput("identifier query parameter is required"))
		return
	}
	profile, err := s.resolver.FetchProfile(r.Context(), identifier)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "remote_fetch_failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": profile})
}

// handleRemotePost fetches a single remote post on demand. KNOTIA objects use
// protocol=knotia with domain=<instance>&id=<post id>; other protocols use
// protocol=<protocol>&id=<object id> through the registered adapter.
func (s *Server) handleRemotePost(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("protocol"))))
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if protocol == "" {
		s.writeError(w, newInvalidInput("valid protocol query parameter is required"))
		return
	}
	if id == "" {
		s.writeError(w, newInvalidInput("id query parameter is required"))
		return
	}
	if protocol == model.ProtocolKnotia {
		domain := strings.TrimSpace(r.URL.Query().Get("domain"))
		if domain == "" {
			s.writeError(w, newInvalidInput("domain query parameter is required for knotia objects"))
			return
		}
		if s.knpFetcher == nil {
			s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "remote KNP object fetching is not available"))
			return
		}
		post, err := s.knpFetcher.FetchRemoteObject(r.Context(), domain, id)
		if err != nil {
			s.writeError(w, newAPIError(http.StatusBadGateway, "remote_fetch_failed", err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"post": post})
		return
	}
	a, ok := s.router.Adapter(protocol)
	if !ok {
		if !protocol.Valid() {
			s.writeError(w, newInvalidInput("unknown protocol"))
			return
		}
		s.writeError(w, &interop.CapabilityError{
			Protocol: protocol,
			Reason:   "no adapter registered for this protocol",
		})
		return
	}
	rp, err := a.FetchPost(r.Context(), id)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "remote_fetch_failed", err.Error()))
		return
	}
	mapped := s.router.MapRemotePost(rp)
	writeJSON(w, http.StatusOK, map[string]any{"post": mapped})
}
