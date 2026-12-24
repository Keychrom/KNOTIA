package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/model"
)

const (
	maxAnnouncementTitleRunes = 80
	maxAnnouncementBodyRunes  = 1000
)

func validateAnnouncementTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", newInvalidInput("title is required")
	}
	if utf8.RuneCountInString(title) > maxAnnouncementTitleRunes {
		return "", newInvalidInput(fmt.Sprintf("title is too long (max %d characters)", maxAnnouncementTitleRunes))
	}
	return title, nil
}

func validateAnnouncementBody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", newInvalidInput("body is required")
	}
	if utf8.RuneCountInString(body) > maxAnnouncementBodyRunes {
		return "", newInvalidInput(fmt.Sprintf("body is too long (max %d characters)", maxAnnouncementBodyRunes))
	}
	return body, nil
}

func parseAnnouncementTime(raw, field string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, newInvalidInput(field + " must be an RFC 3339 timestamp")
	}
	t = t.UTC()
	return &t, nil
}

func parseAnnouncementExpiry(raw string) (*time.Time, error) {
	return parseAnnouncementTime(raw, "expires_at")
}

func validateAnnouncementWindow(publishAt, expiresAt *time.Time) error {
	if publishAt != nil && expiresAt != nil && !expiresAt.After(*publishAt) {
		return newInvalidInput("expires_at must be after publish_at")
	}
	return nil
}

// handleListActiveAnnouncements returns announcements that are active and
// published (publish_at reached) and not expired for logged-in users.
func (s *Server) handleListActiveAnnouncements(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	now := s.clock().UTC()
	s.ProcessDueAnnouncements()
	all := s.store.ListAnnouncements()
	out := make([]model.Announcement, 0)
	for _, a := range all {
		if a.ActiveAt(now) {
			out = append(out, a)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"announcements": out, "count": len(out)})
}

// ProcessDueAnnouncements marks scheduled announcements whose publish time has
// arrived as announced and notifies connected clients. It is called at
// startup, periodically by the server process and when announcement lists are
// requested.
func (s *Server) ProcessDueAnnouncements() {
	now := s.clock().UTC()
	due := s.store.PublishDueAnnouncements(now, s.announcedScheduled())
	if len(due) == 0 {
		return
	}
	s.markAnnouncementsAnnounced(due)
	s.hub.publish("refresh", map[string]any{"topic": "announcements"})
}

func (s *Server) handleAdminListAnnouncements(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	now := s.clock().UTC()
	all := s.store.ListAnnouncements()
	writeJSON(w, http.StatusOK, map[string]any{"announcements": all, "count": len(all), "now": now})
}

func (s *Server) handleAdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Title     string `json:"title"`
		Body      string `json:"body"`
		Active    *bool  `json:"active"`
		PublishAt string `json:"publish_at"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	title, err := validateAnnouncementTitle(req.Title)
	if err != nil {
		s.writeError(w, err)
		return
	}
	body, err := validateAnnouncementBody(req.Body)
	if err != nil {
		s.writeError(w, err)
		return
	}
	publishAt, err := parseAnnouncementTime(req.PublishAt, "publish_at")
	if err != nil {
		s.writeError(w, err)
		return
	}
	expires, err := parseAnnouncementExpiry(req.ExpiresAt)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := validateAnnouncementWindow(publishAt, expires); err != nil {
		s.writeError(w, err)
		return
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	now := s.clock().UTC()
	a := &model.Announcement{
		ID:        model.NewID("announcement"),
		Title:     title,
		Body:      body,
		Active:    active,
		CreatedBy: current.ID,
		CreatedAt: now,
		UpdatedAt: now,
		PublishAt: publishAt,
		ExpiresAt: expires,
	}
	if err := s.store.AddAnnouncement(a); err != nil {
		s.writeError(w, err)
		return
	}
	detail := title
	if state := a.StateAt(now); state != "active" {
		detail += " (" + state + ")"
	}
	s.audit(current, "announcement.create", "announcement", a.ID, detail)
	s.hub.publish("refresh", map[string]any{"topic": "announcements"})
	writeJSON(w, http.StatusCreated, map[string]any{"announcement": a})
}

func (s *Server) handleAdminUpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	a, err := s.store.GetAnnouncement(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	var req struct {
		Title     *string `json:"title"`
		Body      *string `json:"body"`
		Active    *bool   `json:"active"`
		PublishAt *string `json:"publish_at"`
		ExpiresAt *string `json:"expires_at"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Title == nil && req.Body == nil && req.Active == nil && req.PublishAt == nil && req.ExpiresAt == nil {
		s.writeError(w, newInvalidInput("no announcement fields to update"))
		return
	}
	changed := false
	if req.Title != nil {
		title, err := validateAnnouncementTitle(*req.Title)
		if err != nil {
			s.writeError(w, err)
			return
		}
		a.Title = title
		changed = true
	}
	if req.Body != nil {
		body, err := validateAnnouncementBody(*req.Body)
		if err != nil {
			s.writeError(w, err)
			return
		}
		a.Body = body
		changed = true
	}
	if req.Active != nil {
		a.Active = *req.Active
		changed = true
	}
	if req.PublishAt != nil {
		publishAt, err := parseAnnouncementTime(*req.PublishAt, "publish_at")
		if err != nil {
			s.writeError(w, err)
			return
		}
		a.PublishAt = publishAt
		changed = true
	}
	if req.ExpiresAt != nil {
		expires, err := parseAnnouncementExpiry(*req.ExpiresAt)
		if err != nil {
			s.writeError(w, err)
			return
		}
		a.ExpiresAt = expires
		changed = true
	}
	if err := validateAnnouncementWindow(a.PublishAt, a.ExpiresAt); err != nil {
		s.writeError(w, err)
		return
	}
	if changed {
		now := s.clock().UTC()
		a.UpdatedAt = now
		if err := s.store.SaveAnnouncement(a); err != nil {
			s.writeError(w, err)
			return
		}
		detail := a.Title
		if state := a.StateAt(now); state != "active" {
			detail += " (" + state + ")"
		}
		s.audit(current, "announcement.update", "announcement", a.ID, detail)
		s.hub.publish("refresh", map[string]any{"topic": "announcements"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"announcement": a})
}

func (s *Server) handleAdminDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := s.store.DeleteAnnouncement(id); err != nil {
		s.writeError(w, err)
		return
	}
	s.forgetAnnouncementAnnounced(id)
	s.audit(current, "announcement.delete", "announcement", id, "")
	s.hub.publish("refresh", map[string]any{"topic": "announcements"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) registerAnnouncementRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/announcements", s.handleListActiveAnnouncements)
	mux.HandleFunc("GET /api/v1/admin/announcements", s.handleAdminListAnnouncements)
	mux.HandleFunc("POST /api/v1/admin/announcements", s.handleAdminCreateAnnouncement)
	mux.HandleFunc("PATCH /api/v1/admin/announcements/{id}", s.handleAdminUpdateAnnouncement)
	mux.HandleFunc("DELETE /api/v1/admin/announcements/{id}", s.handleAdminDeleteAnnouncement)
}
