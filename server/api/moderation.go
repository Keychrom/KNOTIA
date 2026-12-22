package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func (s *Server) audit(actor *model.Account, action, targetType, targetID, detail string) {
	handle := ""
	if actor != nil {
		handle = actor.Handle
	}
	s.store.AppendAudit(model.AuditEntry{
		ID: model.NewID("audit"), ActorID: actor.ID, ActorHandle: handle,
		Action: action, TargetType: targetType, TargetID: targetID, Detail: detail,
		CreatedAt: s.clock().UTC(),
	})
}

func (s *Server) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Reason     string `json:"reason"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	req.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))
	req.TargetID = strings.TrimSpace(req.TargetID)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.TargetID == "" || req.Reason == "" {
		s.writeError(w, fmt.Errorf("%w: target_id and reason are required", interop.ErrInvalidInput))
		return
	}
	if len(req.Reason) > 2000 {
		s.writeError(w, fmt.Errorf("%w: reason is too long (max 2000 characters)", interop.ErrInvalidInput))
		return
	}
	switch req.TargetType {
	case model.ReportTargetPost:
		if _, err := s.store.GetPost(req.TargetID); err != nil {
			s.writeError(w, err)
			return
		}
	case model.ReportTargetAccount:
		if _, err := s.store.GetAccount(req.TargetID); err != nil {
			s.writeError(w, err)
			return
		}
	default:
		s.writeError(w, fmt.Errorf("%w: target_type must be post or account", interop.ErrInvalidInput))
		return
	}
	report := &model.Report{
		ID:                model.NewID("report"),
		ReporterAccountID: current.ID,
		TargetType:        req.TargetType,
		TargetID:          req.TargetID,
		Reason:            req.Reason,
		Status:            model.ReportStatusOpen,
		CreatedAt:         s.clock().UTC(),
	}
	s.store.CreateReport(report)
	writeJSON(w, http.StatusCreated, report)
}

func (s *Server) handleAdminReports(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	reports := s.store.ListReports(status)
	writeJSON(w, http.StatusOK, map[string]any{"reports": reports, "count": len(reports)})
}

func (s *Server) handleAdminResolveReport(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != model.ReportStatusResolved && action != model.ReportStatusDismissed {
		s.writeError(w, fmt.Errorf("%w: action must be resolved or dismissed", interop.ErrInvalidInput))
		return
	}
	reportID := r.PathValue("id")
	report, err := s.store.ResolveReport(reportID, action, current.ID, strings.TrimSpace(req.Note), s.clock().UTC())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, interop.ErrNotFound)
		} else {
			s.writeError(w, fmt.Errorf("%w: invalid report resolution", interop.ErrInvalidInput))
		}
		return
	}
	s.audit(current, "report."+action, "report", reportID, strings.TrimSpace(req.Note))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAdminDeletePost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	postID := r.PathValue("id")
	post, err := s.store.GetPost(postID)
	if err != nil || post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	now := s.clock().UTC()
	post.Deleted = true
	post.DeletedAt = &now
	if err := s.store.SavePost(post); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "post.delete", "post", postID, "moderation removal")
	s.hub.publish("refresh", map[string]any{"topic": "posts"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	limit := queryInt(r, "limit", 100, 1, 500)
	entries := s.store.ListAudit(limit)
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "count": len(entries)})
}
