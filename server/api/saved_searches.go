package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
)

const maxSavedSearchQueryRunes = 200

func (s *Server) handleListSavedSearches(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	searches := s.store.ListSavedSearches(current.ID)
	writeJSON(w, http.StatusOK, map[string]any{"searches": searches, "count": len(searches)})
}

func (s *Server) handleCreateSavedSearch(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Query string `json:"query"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		s.writeError(w, newInvalidInput("query is required"))
		return
	}
	if utf8.RuneCountInString(query) > maxSavedSearchQueryRunes {
		s.writeError(w, newInvalidInput("query is too long (max 200 characters)"))
		return
	}
	for _, existing := range s.store.ListSavedSearches(current.ID) {
		if strings.EqualFold(strings.TrimSpace(existing.Query), query) {
			writeJSON(w, http.StatusOK, map[string]any{"search": existing, "created": false})
			return
		}
	}
	search := &model.SavedSearch{
		ID:        model.NewID("search"),
		AccountID: current.ID,
		Query:     query,
		CreatedAt: s.clock().UTC(),
	}
	if err := s.store.AddSavedSearch(search); err != nil {
		s.writeError(w, newAPIError(http.StatusConflict, "conflict", "too many saved searches (max 50)"))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"search": search, "created": true})
}

func (s *Server) handleDeleteSavedSearch(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteSavedSearch(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) registerSavedSearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/saved-searches", s.handleListSavedSearches)
	mux.HandleFunc("POST /api/v1/saved-searches", s.handleCreateSavedSearch)
	mux.HandleFunc("DELETE /api/v1/saved-searches/{id}", s.handleDeleteSavedSearch)
}
