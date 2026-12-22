package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxTimelineViewNameRunes = 40
	maxTimelineViewsPerUser  = 20
)

// handleListTimelineViews returns the authenticated account's saved custom
// timeline views.
func (s *Server) handleListTimelineViews(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	views := s.store.ListTimelineViews(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"views": views, "count": len(views)})
}

// handleCreateTimelineView saves a named custom federation timeline view with
// a chosen subset of protocols.
func (s *Server) handleCreateTimelineView(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Name      string   `json:"name"`
		Protocols []string `json:"protocols"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		s.writeError(w, newInvalidInput("name is required"))
		return
	}
	if utf8.RuneCountInString(name) > maxTimelineViewNameRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("name is too long (max %d characters)", maxTimelineViewNameRunes)))
		return
	}
	allowed := make(map[model.Protocol]bool)
	for _, p := range model.TimelineViewProtocols() {
		allowed[p] = true
	}
	protocols := make([]model.Protocol, 0, len(req.Protocols))
	seen := make(map[model.Protocol]bool, len(req.Protocols))
	for _, raw := range req.Protocols {
		p := model.Protocol(strings.ToLower(strings.TrimSpace(raw)))
		if p == "" {
			continue
		}
		if !allowed[p] {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unsupported protocol %q for timeline views", raw)))
			return
		}
		if !seen[p] {
			seen[p] = true
			protocols = append(protocols, p)
		}
	}
	if len(protocols) == 0 {
		s.writeError(w, newInvalidInput("select at least one protocol"))
		return
	}
	if len(s.store.ListTimelineViews(current.ID)) >= maxTimelineViewsPerUser {
		s.writeError(w, newAPIError(http.StatusConflict, "conflict", fmt.Sprintf("too many saved timeline views (max %d)", maxTimelineViewsPerUser)))
		return
	}
	view := &model.TimelineView{
		ID:        model.NewID("view"),
		AccountID: current.ID,
		Name:      name,
		Protocols: protocols,
		CreatedAt: s.clock().UTC(),
	}
	if err := s.store.AddTimelineView(view); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", "a timeline view with this name already exists"))
			return
		}
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"view": view})
}

// handleDeleteTimelineView removes one of the account's saved timeline views.
func (s *Server) handleDeleteTimelineView(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteTimelineView(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
