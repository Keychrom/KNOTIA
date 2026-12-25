package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxDraftContentRunes = 5000
	maxDraftAhead        = 366 * 24 * time.Hour
)

type draftPollRequest struct {
	Options   []string `json:"options"`
	Multiple  bool     `json:"multiple,omitempty"`
	ExpiresIn int      `json:"expires_in,omitempty"`
}

type draftRequest struct {
	Content        string             `json:"content"`
	ContentWarning string             `json:"content_warning"`
	Visibility     string             `json:"visibility"`
	Attachments    []model.Attachment `json:"attachments"`
	QuotedPostID   string             `json:"quoted_post_id"`
	Poll           *draftPollRequest  `json:"poll"`
	ScheduledAt    *string            `json:"scheduled_at"`
}

func (s *Server) buildDraft(current *model.Account, existing *model.Draft, req draftRequest, now time.Time) (*model.Draft, error) {
	visibility := model.Visibility(strings.ToLower(strings.TrimSpace(req.Visibility)))
	if visibility == "" {
		visibility = model.VisibilityPublic
	}
	if !visibility.Valid() {
		return nil, newInvalidInput(fmt.Sprintf("invalid visibility %q", req.Visibility))
	}
	content := strings.TrimSpace(req.Content)
	if utf8.RuneCountInString(content) > maxDraftContentRunes {
		return nil, newInvalidInput(fmt.Sprintf("content is too long (max %d characters)", maxDraftContentRunes))
	}
	contentWarning := strings.TrimSpace(req.ContentWarning)
	if utf8.RuneCountInString(contentWarning) > interop.MaxContentWarningRunes {
		return nil, newInvalidInput(fmt.Sprintf("content_warning is too long (max %d characters)", interop.MaxContentWarningRunes))
	}
	attachments, err := s.validateDMAttachments(req.Attachments)
	if err != nil {
		return nil, err
	}
	var draftPoll *model.DraftPoll
	if req.Poll != nil {
		built, perr := buildPoll(&pollRequest{
			Options:   req.Poll.Options,
			Multiple:  req.Poll.Multiple,
			ExpiresIn: req.Poll.ExpiresIn,
		}, now)
		if perr != nil {
			return nil, perr
		}
		options := make([]string, 0, len(built.Options))
		for _, opt := range built.Options {
			options = append(options, opt.Text)
		}
		draftPoll = &model.DraftPoll{
			Options:   options,
			Multiple:  req.Poll.Multiple,
			ExpiresIn: req.Poll.ExpiresIn,
		}
	}
	quotedID := strings.TrimSpace(req.QuotedPostID)
	if quotedID != "" {
		quoted, qerr := s.store.GetPost(quotedID)
		if qerr != nil || quoted.Deleted {
			return nil, newInvalidInput("quoted post not found")
		}
	}
	if content == "" && len(attachments) == 0 && draftPoll == nil && quotedID == "" {
		return nil, newInvalidInput("draft is empty")
	}
	var scheduledAt *time.Time
	if req.ScheduledAt != nil {
		raw := strings.TrimSpace(*req.ScheduledAt)
		if raw != "" {
			t, terr := time.Parse(time.RFC3339, raw)
			if terr != nil {
				return nil, newInvalidInput("scheduled_at must be an RFC 3339 timestamp")
			}
			t = t.UTC()
			if !t.After(now) {
				return nil, newInvalidInput("scheduled_at must be in the future")
			}
			if t.After(now.Add(maxDraftAhead)) {
				return nil, newInvalidInput("scheduled_at is too far in the future")
			}
			scheduledAt = &t
		}
	}
	status := model.DraftStatusDraft
	if scheduledAt != nil {
		status = model.DraftStatusScheduled
	}
	id := model.NewID("draft")
	createdAt := now
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	}
	return &model.Draft{
		ID:             id,
		AccountID:      current.ID,
		Content:        content,
		ContentWarning: contentWarning,
		Visibility:     visibility,
		Attachments:    attachments,
		QuotedPostID:   quotedID,
		Poll:           draftPoll,
		ScheduledAt:    scheduledAt,
		Status:         status,
		CreatedAt:      createdAt,
		UpdatedAt:      now,
	}, nil
}

func (s *Server) ownerDraft(w http.ResponseWriter, r *http.Request, accountID string) (*model.Draft, bool) {
	draft, err := s.store.GetDraft(r.PathValue("id"))
	if err != nil || draft.AccountID != accountID {
		s.writeError(w, interop.ErrNotFound)
		return nil, false
	}
	return draft, true
}

func (s *Server) handleListDrafts(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	drafts := s.store.ListDrafts(current.ID)
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter != "" {
		filtered := make([]model.Draft, 0, len(drafts))
		for _, d := range drafts {
			if d.Status == statusFilter {
				filtered = append(filtered, d)
			}
		}
		drafts = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": drafts, "count": len(drafts)})
}

func (s *Server) handleCreateDraft(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req draftRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	draft, err := s.buildDraft(current, nil, req, now)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.AddDraft(draft); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"draft": draft})
}

func (s *Server) handleGetDraft(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	draft, ok := s.ownerDraft(w, r, current.ID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (s *Server) handleUpdateDraft(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	existing, ok := s.ownerDraft(w, r, current.ID)
	if !ok {
		return
	}
	var req draftRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	updated, err := s.buildDraft(current, existing, req, s.clock().UTC())
	if err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.SaveDraft(updated); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{"draft": updated})
}

func (s *Server) handleDeleteDraft(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteDraft(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) publishDraft(ctx context.Context, draft *model.Draft) (*interop.PublishResult, error) {
	account, err := s.store.GetAccount(draft.AccountID)
	if err != nil {
		return nil, err
	}
	if account.Disabled {
		return nil, interop.ErrForbidden
	}
	now := s.clock().UTC()
	var poll *model.Poll
	if draft.Poll != nil {
		built, perr := buildPoll(&pollRequest{
			Options:   draft.Poll.Options,
			Multiple:  draft.Poll.Multiple,
			ExpiresIn: draft.Poll.ExpiresIn,
		}, now)
		if perr != nil {
			return nil, perr
		}
		poll = built
	}
	return s.router.CreatePost(ctx, draft.AccountID, interop.PublishInput{
		Content:        draft.Content,
		ContentWarning: draft.ContentWarning,
		Visibility:     draft.Visibility,
		Attachments:    draft.Attachments,
		QuotedPostID:   draft.QuotedPostID,
		Poll:           poll,
	})
}

func (s *Server) handlePublishDraft(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	draft, ok := s.ownerDraft(w, r, current.ID)
	if !ok {
		return
	}
	if !s.enforcePostingPolicy(w, current, draft.Content, draft.ContentWarning) {
		return
	}
	res, err := s.publishDraft(r.Context(), draft)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.recordPosting(current.ID, s.clock().UTC())
	if derr := s.store.DeleteDraft(current.ID, draft.ID); derr != nil && !errors.Is(derr, interop.ErrNotFound) {
		s.logger.Warn("could not delete published draft", "draft", draft.ID, "err", derr)
	}
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"post":       s.postViewFor(res.Post, current.ID),
		"deliveries": res.Deliveries,
	})
}

// ProcessDueScheduled publishes every scheduled draft whose time has come.
// Failed drafts are kept with status "failed" and the error message. It is
// called periodically by the server process.
func (s *Server) ProcessDueScheduled(ctx context.Context) {
	s.ProcessDueAnnouncements()
	s.ProcessDueEmailDigests(ctx)
	now := s.clock().UTC()
	for _, due := range s.store.ListDueScheduled(now) {
		draft := due
		res, err := s.publishDraft(ctx, &draft)
		if err != nil {
			draft.Status = model.DraftStatusFailed
			draft.Error = err.Error()
			draft.UpdatedAt = now
			_ = s.store.SaveDraft(&draft)
			s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": draft.AccountID})
			continue
		}
		_ = s.store.DeleteDraft(draft.AccountID, draft.ID)
		if acct, aerr := s.store.GetAccount(draft.AccountID); aerr == nil {
			s.store.AddNotification(&model.Notification{
				ID:        model.NewID("notif"),
				AccountID: draft.AccountID,
				Type:      "scheduled_post",
				PostID:    res.Post.ID,
				Actor:     model.AuthorFromAccount(acct),
				Summary:   "予約投稿を公開しました",
				CreatedAt: now,
			})
		}
		s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": draft.AccountID})
		s.hub.publish("refresh", map[string]any{"topic": "drafts", "account_id": draft.AccountID})
	}
}

// registerDraftRoutes mounts the draft and scheduled-post endpoints.
func (s *Server) registerDraftRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/drafts", s.handleListDrafts)
	mux.HandleFunc("POST /api/v1/drafts", s.handleCreateDraft)
	mux.HandleFunc("GET /api/v1/drafts/{id}", s.handleGetDraft)
	mux.HandleFunc("PUT /api/v1/drafts/{id}", s.handleUpdateDraft)
	mux.HandleFunc("DELETE /api/v1/drafts/{id}", s.handleDeleteDraft)
	mux.HandleFunc("POST /api/v1/drafts/{id}/publish", s.handlePublishDraft)
}
