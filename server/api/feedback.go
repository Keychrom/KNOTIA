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
	maxFeedbackSubjectRunes = 80
	maxFeedbackMessageRunes = 2000
	maxFeedbackReplyRunes   = 2000
)

type feedbackReporter struct {
	ID          string `json:"id"`
	Username    string `json:"username,omitempty"`
	Handle      string `json:"handle,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	AvatarURL   string `json:"avatar_url,omitempty"`
}

type feedbackView struct {
	model.Feedback
	Reporter *feedbackReporter `json:"reporter,omitempty"`
}

func (s *Server) feedbackViewFor(f model.Feedback, includeReporter bool) feedbackView {
	v := feedbackView{Feedback: f}
	if includeReporter {
		if acct, err := s.store.GetAccount(f.AccountID); err == nil {
			v.Reporter = &feedbackReporter{
				ID:          acct.ID,
				Username:    acct.Username,
				Handle:      acct.Handle,
				DisplayName: acct.DisplayName,
				AvatarURL:   acct.AvatarURL,
			}
		}
	}
	return v
}

func validFeedbackCategory(c string) bool {
	return c == model.FeedbackCategoryBug || c == model.FeedbackCategoryFeature || c == model.FeedbackCategoryOther
}

func validFeedbackStatus(s string) bool {
	switch s {
	case model.FeedbackStatusOpen, model.FeedbackStatusInProgress, model.FeedbackStatusResolved, model.FeedbackStatusDismissed:
		return true
	}
	return false
}

func (s *Server) handleCreateFeedback(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedbackLimiter.allow("feedback|"+current.ID, s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many feedback submissions; try again later"))
		return
	}
	var req struct {
		Category string `json:"category"`
		Subject  string `json:"subject"`
		Message  string `json:"message"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	category := strings.ToLower(strings.TrimSpace(req.Category))
	if category == "" {
		category = model.FeedbackCategoryOther
	}
	if !validFeedbackCategory(category) {
		s.writeError(w, newInvalidInput("category must be bug, feature or other"))
		return
	}
	subject := strings.TrimSpace(req.Subject)
	if utf8.RuneCountInString(subject) > maxFeedbackSubjectRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("subject is too long (max %d characters)", maxFeedbackSubjectRunes)))
		return
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		s.writeError(w, newInvalidInput("message is required"))
		return
	}
	if utf8.RuneCountInString(message) > maxFeedbackMessageRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("message is too long (max %d characters)", maxFeedbackMessageRunes)))
		return
	}
	now := s.clock().UTC()
	fb := &model.Feedback{
		ID:        model.NewID("feedback"),
		AccountID: current.ID,
		Category:  category,
		Subject:   subject,
		Message:   message,
		Status:    model.FeedbackStatusOpen,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.AddFeedback(fb); err != nil {
		s.writeError(w, err)
		return
	}
	s.emitWebhookEvent(model.WebhookEventFeedbackCreated, map[string]any{
		"feedback_id": fb.ID, "account_id": fb.AccountID, "category": fb.Category,
		"subject": fb.Subject, "message": fb.Message, "created_at": fb.CreatedAt,
	})
	s.hub.publish("refresh", map[string]any{"topic": "feedback", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"feedback": s.feedbackViewFor(*fb, false)})
}

func (s *Server) handleListOwnFeedback(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	items := s.store.ListFeedback(current.ID)
	views := make([]feedbackView, 0, len(items))
	for _, f := range items {
		views = append(views, s.feedbackViewFor(f, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{"feedback": views, "count": len(views)})
}

func (s *Server) handleAdminListFeedback(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	category := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("category")))
	if status != "" && !validFeedbackStatus(status) {
		s.writeError(w, newInvalidInput("unknown feedback status"))
		return
	}
	if category != "" && !validFeedbackCategory(category) {
		s.writeError(w, newInvalidInput("unknown feedback category"))
		return
	}
	all := s.store.ListAllFeedback()
	openCount := 0
	for _, f := range all {
		if f.Status == model.FeedbackStatusOpen {
			openCount++
		}
	}
	views := make([]feedbackView, 0, len(all))
	for _, f := range all {
		if status != "" && f.Status != status {
			continue
		}
		if category != "" && f.Category != category {
			continue
		}
		views = append(views, s.feedbackViewFor(f, true))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"feedback":   views,
		"count":      len(views),
		"open_count": openCount,
		"total":      len(all),
	})
}

func (s *Server) handleAdminUpdateFeedback(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	fb, err := s.store.GetFeedback(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	var req struct {
		Status     *string `json:"status"`
		AdminReply *string `json:"admin_reply"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Status == nil && req.AdminReply == nil {
		s.writeError(w, newInvalidInput("provide status and/or admin_reply"))
		return
	}
	changed := false
	statusDetail := ""
	if req.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*req.Status))
		if !validFeedbackStatus(status) {
			s.writeError(w, newInvalidInput("status must be open, in_progress, resolved or dismissed"))
			return
		}
		if status != fb.Status {
			fb.Status = status
			changed = true
			statusDetail = "status=" + status
		}
	}
	if req.AdminReply != nil {
		reply := strings.TrimSpace(*req.AdminReply)
		if utf8.RuneCountInString(reply) > maxFeedbackReplyRunes {
			s.writeError(w, newInvalidInput(fmt.Sprintf("admin_reply is too long (max %d characters)", maxFeedbackReplyRunes)))
			return
		}
		if reply != fb.AdminReply {
			fb.AdminReply = reply
			changed = true
			if statusDetail == "" {
				statusDetail = "reply updated"
			} else {
				statusDetail += ", reply updated"
			}
		}
	}
	if changed {
		now := s.clock().UTC()
		fb.AdminID = current.ID
		fb.UpdatedAt = now
		if err := s.store.SaveFeedback(fb); err != nil {
			s.writeError(w, err)
			return
		}
		s.audit(current, "feedback.update", "feedback", fb.ID, statusDetail)
		if fb.AccountID != current.ID {
			s.store.AddNotification(&model.Notification{
				ID:         model.NewID("notif"),
				AccountID:  fb.AccountID,
				Type:       model.NotificationFeedback,
				FeedbackID: fb.ID,
				Actor:      model.AuthorFromAccount(current),
				Summary:    "フィードバックの対応が更新されました",
				CreatedAt:  now,
			})
			s.hub.publish("refresh", map[string]any{"topic": "notifications", "account_id": fb.AccountID})
		}
	}
	s.hub.publish("refresh", map[string]any{"topic": "feedback", "account_id": fb.AccountID})
	writeJSON(w, http.StatusOK, map[string]any{"feedback": s.feedbackViewFor(*fb, true)})
}

func (s *Server) handleNotificationReadOne(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.MarkNotificationRead(current.ID, r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, interopNotFound())
			return
		}
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "notifications", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) registerFeedbackRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/feedback", s.handleCreateFeedback)
	mux.HandleFunc("GET /api/v1/feedback", s.handleListOwnFeedback)
	mux.HandleFunc("GET /api/v1/admin/feedback", s.handleAdminListFeedback)
	mux.HandleFunc("PATCH /api/v1/admin/feedback/{id}", s.handleAdminUpdateFeedback)
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", s.handleNotificationReadOne)
}
