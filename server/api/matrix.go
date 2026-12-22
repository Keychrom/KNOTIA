package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
)

// handleMatrixRooms returns Matrix public room directories for the configured
// homeservers (or one explicit server query parameter).
func (s *Server) handleMatrixRooms(w http.ResponseWriter, r *http.Request) {
	if s.matrixService == nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "matrix_not_configured", "Matrix integration is not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	rooms, servers, err := s.matrixService.ListPublicRooms(ctx, r.URL.Query().Get("server"))
	if err != nil {
		switch {
		case errors.Is(err, adapter.ErrInvalidInput):
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", err.Error()))
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "matrix_rooms_failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rooms": rooms, "count": len(rooms), "servers": servers,
	})
}

// handleMatrixRoomMessages returns recent room messages mapped to KNOTIA posts.
// Message reads use the configured Matrix access token or guest registration.
func (s *Server) handleMatrixRoomMessages(w http.ResponseWriter, r *http.Request) {
	if s.matrixService == nil {
		s.writeError(w, newAPIError(http.StatusServiceUnavailable, "matrix_not_configured", "Matrix integration is not configured"))
		return
	}
	roomID := strings.TrimSpace(r.PathValue("roomID"))
	if roomID == "" {
		s.writeError(w, newInvalidInput("room_id is required"))
		return
	}
	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 50 {
			s.writeError(w, newInvalidInput("limit must be between 1 and 50"))
			return
		}
		limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	posts, room, server, err := s.matrixService.RoomTimeline(ctx, r.URL.Query().Get("server"), roomID, limit)
	if err != nil {
		switch {
		case errors.Is(err, adapter.ErrInvalidInput):
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", err.Error()))
		case errors.Is(err, adapter.ErrNotFound):
			s.writeError(w, newAPIError(http.StatusNotFound, "not_found", err.Error()))
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "matrix_messages_failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"room_id": roomID, "server": server, "room": room, "posts": posts, "count": len(posts),
	})
}
