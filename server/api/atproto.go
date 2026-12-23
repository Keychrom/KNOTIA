package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// ATProtoSessionInspector reports an account's in-memory PDS session state.
type ATProtoSessionInspector interface {
	SessionInfo(accountID string) (did, handle, pds string, ok bool)
}

// handleATProtoSessionStatus reports whether the current account has an
// in-memory AT Protocol PDS session. Tokens are never returned.
func (s *Server) handleATProtoSessionStatus(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	resp := map[string]any{"connected": false}
	if inspector, ok := s.atprotoSessions.(ATProtoSessionInspector); ok {
		if did, handle, pds, connected := inspector.SessionInfo(current.ID); connected {
			resp = map[string]any{"connected": true, "did": did, "handle": handle, "pds": pds}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleATProtoSession logs an account into its AT Protocol PDS with an app
// password. Tokens stay in server memory (never returned or persisted) and
// the session is only accepted when it matches a verified linked identity.
func (s *Server) handleATProtoSession(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.atprotoSessions == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	var req struct {
		Identifier  string `json:"identifier"`
		AppPassword string `json:"app_password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	req.Identifier = strings.TrimPrefix(strings.TrimSpace(req.Identifier), "@")
	if req.Identifier == "" || req.AppPassword == "" {
		s.writeError(w, fmt.Errorf("%w: identifier and app_password are required", interop.ErrInvalidInput))
		return
	}
	did, handle, pds, err := s.atprotoSessions.CreateSession(r.Context(), current.ID, req.Identifier, req.AppPassword)
	if err != nil {
		switch {
		case errors.Is(err, adapter.ErrUnauthorized):
			s.writeError(w, newAPIError(http.StatusUnauthorized, "atproto_auth_failed", err.Error()))
		case errors.Is(err, adapter.ErrNotFound):
			s.writeError(w, newAPIError(http.StatusBadRequest, "atproto_identity_not_found", err.Error()))
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "atproto_session_failed", err.Error()))
		}
		return
	}
	matched := false
	for _, li := range s.store.ListIdentities(current.ID) {
		if li.Protocol != model.ProtocolATProto || !li.Verified {
			continue
		}
		id := strings.TrimPrefix(strings.TrimSpace(li.Identifier), "@")
		if strings.EqualFold(id, did) || strings.EqualFold(id, handle) {
			matched = true
			break
		}
	}
	if !matched {
		s.atprotoSessions.DeleteSession(current.ID)
		s.writeError(w, newAPIError(http.StatusForbidden, "forbidden", "no verified linked AT Protocol identity matches this session"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"did": did, "handle": handle, "pds": pds})
	s.hub.publish("refresh", map[string]any{"topic": "atproto", "account_id": current.ID})
}
