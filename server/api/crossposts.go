package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type crosspostView struct {
	ID        string         `json:"id"`
	Protocol  model.Protocol `json:"protocol"`
	RemoteID  string         `json:"remote_id"`
	Target    string         `json:"target,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

func crosspostViewFromDelivery(d model.Delivery) crosspostView {
	return crosspostView{
		ID: d.ID, Protocol: d.Protocol, RemoteID: d.RemoteObjectID,
		Target: d.Target, CreatedAt: d.CreatedAt,
	}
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
			items = append(items, crosspostViewFromDelivery(d))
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
	protocol := model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol)))
	switch protocol {
	case model.ProtocolNostr, model.ProtocolConcrnt, model.ProtocolMatrix:
	default:
		s.writeError(w, newInvalidInput("protocol must be nostr, concrnt or matrix"))
		return
	}
	remoteID := strings.TrimSpace(req.RemoteID)
	if remoteID == "" || len(remoteID) > 2048 {
		s.writeError(w, newInvalidInput("remote_id is required and must be at most 2048 bytes"))
		return
	}
	target := strings.TrimSpace(req.Target)
	if len(target) > 512 {
		s.writeError(w, newInvalidInput("target is too long (max 512 bytes)"))
		return
	}
	for _, d := range s.store.ListDeliveriesForPost(post.ID) {
		if d.Capability == "crosspost" && d.Protocol == protocol && d.RemoteObjectID == remoteID {
			writeJSON(w, http.StatusOK, map[string]any{
				"crosspost": crosspostViewFromDelivery(d), "created": false,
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
		"crosspost": crosspostViewFromDelivery(d), "created": true,
	})
}
