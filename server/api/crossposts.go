package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type crosspostView struct {
	ID           string         `json:"id"`
	PostID       string         `json:"post_id,omitempty"`
	Protocol     model.Protocol `json:"protocol"`
	RemoteID     string         `json:"remote_id"`
	Target       string         `json:"target,omitempty"`
	ServerDelete bool           `json:"server_delete,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}

type bridgeNoteDeleter interface {
	PublishBridgeDeletion(ctx context.Context, eventIDs []string) (eventID string, accepted, total int, err error)
}

func (s *Server) crosspostView(d model.Delivery) crosspostView {
	v := crosspostView{
		ID: d.ID, PostID: d.PostID, Protocol: d.Protocol, RemoteID: d.RemoteObjectID,
		Target: d.Target, CreatedAt: d.CreatedAt,
	}
	if d.Protocol == model.ProtocolNostr && strings.HasPrefix(d.Target, "bridge:") && s.nostrBridge != nil {
		if configured, pubkey, _ := s.nostrBridge.BridgeInfo(); configured {
			targetPub := strings.TrimPrefix(d.Target, "bridge:")
			if strings.EqualFold(targetPub, pubkey) {
				if _, ok := s.nostrBridge.(bridgeNoteDeleter); ok {
					v.ServerDelete = true
				}
			}
		}
	}
	return v
}

func parseCrosspostInput(protocolRaw, remoteIDRaw, targetRaw string) (model.Protocol, string, string, error) {
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(protocolRaw)))
	switch protocol {
	case model.ProtocolNostr, model.ProtocolConcrnt, model.ProtocolMatrix:
	default:
		return "", "", "", newInvalidInput("protocol must be nostr, concrnt or matrix")
	}
	remoteID := strings.TrimSpace(remoteIDRaw)
	if remoteID == "" || len(remoteID) > 2048 {
		return "", "", "", newInvalidInput("remote_id is required and must be at most 2048 bytes")
	}
	target := strings.TrimSpace(targetRaw)
	if len(target) > 512 {
		return "", "", "", newInvalidInput("target is too long (max 512 bytes)")
	}
	return protocol, remoteID, target, nil
}

func (s *Server) ownedPostForCrossposts(w http.ResponseWriter, r *http.Request, accountID string) (*model.Post, bool) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return nil, false
	}
	if post.Author.LocalAccountID != accountID {
		s.writeError(w, interop.ErrForbidden)
		return nil, false
	}
	return post, true
}

// handleListPostCrossposts returns browser-side crosspost mappings registered
// for a native post owned by the authenticated account.
func (s *Server) handleListPostCrossposts(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	post, ok := s.ownedPostForCrossposts(w, r, current.ID)
	if !ok {
		return
	}
	items := make([]crosspostView, 0)
	for _, d := range s.store.ListDeliveriesForPost(post.ID) {
		if d.Capability == "crosspost" && d.RemoteObjectID != "" {
			items = append(items, s.crosspostView(d))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"crossposts": items, "count": len(items)})
}

// handleRegisterCrosspost records the remote object ID of a client-side
// crosspost (Nostr personal/bridge event, Concrnt document key, or Matrix
// event) so deleting the native post can propagate the deletion.
func (s *Server) handleRegisterCrosspost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	post, ok := s.ownedPostForCrossposts(w, r, current.ID)
	if !ok {
		return
	}
	var req struct {
		Protocol string `json:"protocol"`
		RemoteID string `json:"remote_id"`
		Target   string `json:"target"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	protocol, remoteID, target, verr := parseCrosspostInput(req.Protocol, req.RemoteID, req.Target)
	if verr != nil {
		s.writeError(w, verr)
		return
	}
	for _, d := range s.store.ListDeliveriesForPost(post.ID) {
		if d.Capability == "crosspost" && d.Protocol == protocol && d.RemoteObjectID == remoteID {
			writeJSON(w, http.StatusOK, map[string]any{
				"crosspost": s.crosspostView(d), "created": false,
			})
			return
		}
	}
	d := model.Delivery{
		ID: model.NewID("delivery"), AccountID: current.ID, PostID: post.ID,
		Protocol: protocol, Capability: "crosspost", Target: target,
		RemoteObjectID: remoteID, Status: model.DeliveryDelivered,
		CreatedAt: s.clock().UTC(),
	}
	s.store.AddDelivery(d)
	writeJSON(w, http.StatusCreated, map[string]any{
		"crosspost": s.crosspostView(d), "created": true,
	})
}

// handleListCrossposts returns every crosspost registered by the current
// account, including standalone crossposts that have no native KNOTIA post.
func (s *Server) handleListCrossposts(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	items := make([]crosspostView, 0)
	for _, d := range s.store.ListDeliveries(current.ID) {
		if d.Capability == "crosspost" && d.RemoteObjectID != "" {
			items = append(items, s.crosspostView(d))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"crossposts": items, "count": len(items)})
}

// handleRegisterStandaloneCrosspost records a browser-side crosspost that was
// posted to an external platform without creating a native KNOTIA post.
func (s *Server) handleRegisterStandaloneCrosspost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		Protocol string `json:"protocol"`
		RemoteID string `json:"remote_id"`
		Target   string `json:"target"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	protocol, remoteID, target, verr := parseCrosspostInput(req.Protocol, req.RemoteID, req.Target)
	if verr != nil {
		s.writeError(w, verr)
		return
	}
	for _, d := range s.store.ListDeliveries(current.ID) {
		if d.Capability == "crosspost" && d.Protocol == protocol && d.RemoteObjectID == remoteID {
			writeJSON(w, http.StatusOK, map[string]any{
				"crosspost": s.crosspostView(d), "created": false,
			})
			return
		}
	}
	d := model.Delivery{
		ID: model.NewID("delivery"), AccountID: current.ID, PostID: "",
		Protocol: protocol, Capability: "crosspost", Target: target,
		RemoteObjectID: remoteID, Status: model.DeliveryDelivered,
		CreatedAt: s.clock().UTC(),
	}
	s.store.AddDelivery(d)
	s.hub.publish("refresh", map[string]any{"topic": "crossposts", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"crosspost": s.crosspostView(d), "created": true,
	})
}

func (s *Server) ownedCrosspost(w http.ResponseWriter, r *http.Request, accountID string) (model.Delivery, bool) {
	d, ok := s.store.GetDelivery(r.PathValue("id"))
	if !ok || d.Capability != "crosspost" {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", "crosspost not found"))
		return model.Delivery{}, false
	}
	if d.AccountID != accountID {
		s.writeError(w, interop.ErrForbidden)
		return model.Delivery{}, false
	}
	return d, true
}

// handleDeleteCrosspost removes a crosspost registry entry owned by the
// current account. It does not delete the remote object itself.
func (s *Server) handleDeleteCrosspost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	d, ok := s.ownedCrosspost(w, r, current.ID)
	if !ok {
		return
	}
	s.store.RemoveDelivery(d.ID)
	s.hub.publish("refresh", map[string]any{"topic": "crossposts", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteCrosspostRemote deletes a crosspost on the remote service for
// protocols where KNOTIA holds the signing capability (currently the instance
// Nostr bridge). Personal Nostr, Concrnt and Matrix deletions are performed in
// the browser with the user's own credentials.
func (s *Server) handleDeleteCrosspostRemote(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	d, ok := s.ownedCrosspost(w, r, current.ID)
	if !ok {
		return
	}
	if d.Protocol != model.ProtocolNostr || !strings.HasPrefix(d.Target, "bridge:") {
		s.writeError(w, newInvalidInput("server-side deletion is only available for Nostr bridge crossposts; delete from the browser for personal keys, Concrnt or Matrix"))
		return
	}
	if s.nostrBridge == nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "nostr_bridge_unavailable", "Nostr bridge is not configured"))
		return
	}
	configured, pubkey, _ := s.nostrBridge.BridgeInfo()
	if !configured || !strings.EqualFold(strings.TrimPrefix(d.Target, "bridge:"), pubkey) {
		s.writeError(w, newInvalidInput("crosspost was not signed by the current instance Nostr bridge key"))
		return
	}
	deleter, ok := s.nostrBridge.(bridgeNoteDeleter)
	if !ok {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "Nostr bridge does not support deletion"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	eventID, accepted, total, err := deleter.PublishBridgeDeletion(ctx, []string{d.RemoteObjectID})
	if err != nil || accepted == 0 {
		msg := "relay did not accept the deletion event"
		if err != nil {
			msg = err.Error()
		}
		s.writeError(w, newAPIError(http.StatusBadGateway, "relay_publish_failed", msg))
		return
	}
	s.store.RemoveDelivery(d.ID)
	s.hub.publish("refresh", map[string]any{"topic": "crossposts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":         true,
		"event_id":        eventID,
		"accepted_relays": accepted,
		"total_relays":    total,
	})
}
