package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const maxNostrEventBody = 128 << 10

// handleNostrEvent accepts a client-signed Nostr event, verifies that its
// author pubkey matches a verified linked Nostr identity of the authenticated
// account, and broadcasts it to the configured relays. The server never sees
// or stores private keys.
func (s *Server) handleNostrEvent(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.nostrPub == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxNostrEventBody+1))
	if err != nil {
		s.writeError(w, fmt.Errorf("%w: could not read request body", interop.ErrInvalidInput))
		return
	}
	if len(body) > maxNostrEventBody {
		s.writeError(w, newAPIError(http.StatusRequestEntityTooLarge, "too_large", "Nostr event exceeds maximum size"))
		return
	}
	eventID, pubkey, err := s.nostrPub.ParseSignedEventInfo(body)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_event", err.Error()))
		return
	}
	matched := false
	for _, li := range s.store.ListIdentities(current.ID) {
		if li.Protocol != model.ProtocolNostr || !li.Verified {
			continue
		}
		if hexKey, err := s.nostrPub.IdentityPubKeyHex(r.Context(), li.Identifier); err == nil && strings.EqualFold(hexKey, pubkey) {
			matched = true
			break
		}
	}
	if !matched {
		s.writeError(w, newAPIError(http.StatusForbidden, "forbidden", "event pubkey is not a verified linked Nostr identity of the current account"))
		return
	}
	pubCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	accepted, total, err := s.nostrPub.PublishSignedEventInfo(pubCtx, body)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "relay_publish_failed", err.Error()))
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "nostr", "account_id": current.ID})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"event_id":        eventID,
		"pubkey":          pubkey,
		"accepted_relays": accepted,
		"total_relays":    total,
	})
}
