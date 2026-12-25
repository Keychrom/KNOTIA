package api

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	s.emitWebhookEvent(model.WebhookEventReportCreated, map[string]any{
		"report_id": report.ID, "target_type": report.TargetType, "target_id": report.TargetID,
		"reporter_account_id": report.ReporterAccountID, "reason": report.Reason,
		"created_at": report.CreatedAt,
	})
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
	s.emitWebhookEvent(model.WebhookEventReportResolved, map[string]any{
		"report_id": report.ID, "action": action, "status": report.Status,
		"target_type": report.TargetType, "target_id": report.TargetID,
		"resolution_note": report.ResolutionNote, "resolved_by": current.ID,
	})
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

func parseAuditBound(raw string, endOfDay bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		t = t.UTC()
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%w: from/to must be RFC 3339 or YYYY-MM-DD", interop.ErrInvalidInput)
}

func auditCSVField(raw string) string {
	// Neutralise spreadsheet formula injection for exported operator data.
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + raw
		}
	}
	return raw
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	from, err := parseAuditBound(q.Get("from"), false)
	if err != nil {
		s.writeError(w, err)
		return
	}
	to, err := parseAuditBound(q.Get("to"), true)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if !from.IsZero() && !to.IsZero() && to.Before(from) {
		s.writeError(w, newInvalidInput("to must be after from"))
		return
	}
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		s.writeError(w, newInvalidInput("format must be json or csv"))
		return
	}
	defaultLimit := 100
	if format == "csv" {
		defaultLimit = 5000
	}
	limit := queryInt(r, "limit", defaultLimit, 1, 5000)
	filter := store.AuditFilter{
		Query:      q.Get("q"),
		Action:     q.Get("action"),
		Actor:      q.Get("actor"),
		TargetType: q.Get("target_type"),
		TargetID:   q.Get("target_id"),
		From:       from,
		To:         to,
		Limit:      limit,
	}
	entries := s.store.ListAuditFilter(filter)
	if format == "csv" {
		s.audit(current, "audit.export", "audit", "csv", fmt.Sprintf("%d entries", len(entries)))
		filename := "knotia-audit-" + s.clock().UTC().Format("20060102-150405") + ".csv"
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0xef, 0xbb, 0xbf})
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"created_at", "actor_id", "actor_handle", "action", "target_type", "target_id", "detail", "id"})
		for _, e := range entries {
			_ = cw.Write([]string{
				e.CreatedAt.UTC().Format(time.RFC3339),
				auditCSVField(e.ActorID),
				auditCSVField(e.ActorHandle),
				auditCSVField(e.Action),
				auditCSVField(e.TargetType),
				auditCSVField(e.TargetID),
				auditCSVField(e.Detail),
				e.ID,
			})
		}
		cw.Flush()
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"count":   len(entries),
		"actions": s.store.ListAuditActions(),
		"filters": map[string]any{
			"q": q.Get("q"), "action": q.Get("action"), "actor": q.Get("actor"),
			"target_type": q.Get("target_type"), "target_id": q.Get("target_id"),
			"from": q.Get("from"), "to": q.Get("to"), "limit": strconv.Itoa(limit),
		},
	})
}
