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
	name, err := validateTimelineViewName(req.Name)
	if err != nil {
		s.writeError(w, err)
		return
	}
	protocols, err := parseTimelineViewProtocols(req.Protocols)
	if err != nil {
		s.writeError(w, err)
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

func validateTimelineViewName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", newInvalidInput("name is required")
	}
	if utf8.RuneCountInString(name) > maxTimelineViewNameRunes {
		return "", newInvalidInput(fmt.Sprintf("name is too long (max %d characters)", maxTimelineViewNameRunes))
	}
	return name, nil
}

func parseTimelineViewProtocols(raw []string) ([]model.Protocol, error) {
	allowed := make(map[model.Protocol]bool)
	for _, p := range model.TimelineViewProtocols() {
		allowed[p] = true
	}
	protocols := make([]model.Protocol, 0, len(raw))
	seen := make(map[model.Protocol]bool, len(raw))
	for _, value := range raw {
		p := model.Protocol(strings.ToLower(strings.TrimSpace(value)))
		if p == "" {
			continue
		}
		if !allowed[p] {
			return nil, newInvalidInput(fmt.Sprintf("unsupported protocol %q for timeline views", value))
		}
		if !seen[p] {
			seen[p] = true
			protocols = append(protocols, p)
		}
	}
	if len(protocols) == 0 {
		return nil, newInvalidInput("select at least one protocol")
	}
	return protocols, nil
}

// handleUpdateTimelineView renames and/or changes the protocols of an existing
// saved view owned by the caller.
func (s *Server) handleUpdateTimelineView(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Name      *string   `json:"name"`
		Protocols *[]string `json:"protocols"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Name == nil && req.Protocols == nil {
		s.writeError(w, newInvalidInput("provide name and/or protocols"))
		return
	}
	id := r.PathValue("id")
	var existing *model.TimelineView
	for _, v := range s.store.ListTimelineViews(current.ID) {
		if v.ID == id {
			copy := v
			existing = &copy
			break
		}
	}
	if existing == nil {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", "timeline view not found"))
		return
	}
	name := existing.Name
	if req.Name != nil {
		validated, err := validateTimelineViewName(*req.Name)
		if err != nil {
			s.writeError(w, err)
			return
		}
		name = validated
	}
	protocols := existing.Protocols
	if req.Protocols != nil {
		validated, err := parseTimelineViewProtocols(*req.Protocols)
		if err != nil {
			s.writeError(w, err)
			return
		}
		protocols = validated
	}
	updated, err := s.store.UpdateTimelineView(current.ID, id, name, protocols)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", "a timeline view with this name already exists"))
			return
		}
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"view": updated})
}

// handleReorderTimelineViews replaces the order of the caller's saved views.
// The ids array must contain every saved view of the account exactly once.
func (s *Server) handleReorderTimelineViews(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	existing := s.store.ListTimelineViews(current.ID)
	known := make(map[string]bool, len(existing))
	for _, v := range existing {
		known[v.ID] = true
	}
	if len(req.IDs) != len(existing) {
		s.writeError(w, newInvalidInput("ids must list every saved timeline view exactly once"))
		return
	}
	seen := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if !known[id] || seen[id] {
			s.writeError(w, newInvalidInput("ids must list every saved timeline view exactly once"))
			return
		}
		seen[id] = true
	}
	if err := s.store.ReorderTimelineViews(current.ID, req.IDs); err != nil {
		s.writeError(w, err)
		return
	}
	views := s.store.ListTimelineViews(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"views": views, "count": len(views)})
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
