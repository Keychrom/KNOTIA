package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxDMMessageRunes        = 4000
	maxDMAttachments         = 4
	maxDMParticipants        = 20
	maxDMGroupTitleRunes     = 80
	maxDMAttachmentDescRunes = 300
)

type dmParticipantView struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Handle      string `json:"handle"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url,omitempty"`
}

type dmConversationView struct {
	ID                string               `json:"id"`
	Kind              string               `json:"kind"`
	Title             string               `json:"title,omitempty"`
	DisplayTitle      string               `json:"display_title"`
	Participants      []dmParticipantView  `json:"participants"`
	OtherParticipants []dmParticipantView  `json:"other_participants"`
	LastMessage       *model.DirectMessage `json:"last_message,omitempty"`
	UnreadCount       int                  `json:"unread_count"`
	CreatedAt         time.Time            `json:"created_at"`
	UpdatedAt         time.Time            `json:"updated_at"`
}

func (s *Server) dmParticipant(accountID string) (dmParticipantView, bool) {
	acct, err := s.store.GetAccount(accountID)
	if err != nil {
		return dmParticipantView{}, false
	}
	return dmParticipantView{
		ID:          acct.ID,
		Username:    acct.Username,
		Handle:      acct.Handle,
		DisplayName: acct.DisplayName,
		AvatarURL:   acct.AvatarURL,
	}, true
}

func (s *Server) dmConversationView(conv model.Conversation, viewerID string) dmConversationView {
	view := dmConversationView{
		ID:                conv.ID,
		Kind:              conv.Kind,
		Title:             conv.Title,
		CreatedAt:         conv.CreatedAt,
		UpdatedAt:         conv.UpdatedAt,
		Participants:      make([]dmParticipantView, 0, len(conv.ParticipantIDs)),
		OtherParticipants: make([]dmParticipantView, 0, len(conv.ParticipantIDs)),
	}
	names := make([]string, 0, len(conv.ParticipantIDs))
	for _, pid := range conv.ParticipantIDs {
		p, ok := s.dmParticipant(pid)
		if !ok {
			continue
		}
		view.Participants = append(view.Participants, p)
		if pid != viewerID {
			view.OtherParticipants = append(view.OtherParticipants, p)
			name := p.DisplayName
			if name == "" {
				name = p.Handle
			}
			if name != "" {
				names = append(names, name)
			}
		}
	}
	if conv.Kind == model.ConversationKindGroup {
		if conv.Title != "" {
			view.DisplayTitle = conv.Title
		} else {
			view.DisplayTitle = strings.Join(names, ", ")
		}
	} else if len(names) > 0 {
		view.DisplayTitle = names[0]
	} else {
		view.DisplayTitle = "ダイレクトメッセージ"
	}
	if last, err := s.store.LatestDirectMessage(conv.ID); err == nil {
		view.LastMessage = last
	}
	view.UnreadCount = s.store.UnreadDirectMessages(conv.ID, viewerID)
	return view
}

// resolveDMAccount resolves an account ID or handle to a local account.
func (s *Server) resolveDMAccount(raw string) (*model.Account, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, newInvalidInput("empty participant")
	}
	if strings.HasPrefix(v, "urn:knotia:") {
		if acct, err := s.store.GetAccount(v); err == nil {
			return acct, nil
		}
	}
	if acct, err := s.store.GetAccountByHandle(v); err == nil {
		return acct, nil
	}
	if acct, err := s.store.GetAccount(v); err == nil {
		return acct, nil
	}
	return nil, newInvalidInput(fmt.Sprintf("unknown local account %q", raw))
}

func (s *Server) handleListDMConversations(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	convs := s.store.ListConversations(current.ID)
	views := make([]dmConversationView, 0, len(convs))
	totalUnread := 0
	for _, conv := range convs {
		v := s.dmConversationView(conv, current.ID)
		totalUnread += v.UnreadCount
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversations": views,
		"count":         len(views),
		"total_unread":  totalUnread,
	})
}

func (s *Server) handleCreateDMConversation(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Participants []string `json:"participants"`
		Title        string   `json:"title"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(req.Participants) == 0 {
		s.writeError(w, newInvalidInput("participants is required"))
		return
	}
	seen := map[string]bool{current.ID: true}
	others := make([]*model.Account, 0, len(req.Participants))
	for _, raw := range req.Participants {
		acct, err := s.resolveDMAccount(raw)
		if err != nil {
			s.writeError(w, err)
			return
		}
		if seen[acct.ID] {
			continue
		}
		if acct.Disabled {
			s.writeError(w, newInvalidInput(fmt.Sprintf("account %s is disabled", acct.Handle)))
			return
		}
		seen[acct.ID] = true
		others = append(others, acct)
	}
	if len(others) == 0 {
		s.writeError(w, newInvalidInput("select at least one other participant"))
		return
	}
	if len(others)+1 > maxDMParticipants {
		s.writeError(w, newInvalidInput(fmt.Sprintf("too many participants (max %d)", maxDMParticipants)))
		return
	}
	for _, other := range others {
		if s.isBlockedBetween(current.ID, model.AuthorFromAccount(other)) {
			s.writeBlockedError(w)
			return
		}
	}
	now := s.clock().UTC()
	if len(others) == 1 {
		other := others[0]
		if existing, err := s.store.FindDirectConversation(current.ID, other.ID); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"conversation": s.dmConversationView(*existing, current.ID),
				"created":      false,
			})
			return
		}
		conv := &model.Conversation{
			ID:             model.NewID("conv"),
			Kind:           model.ConversationKindDirect,
			ParticipantIDs: []string{current.ID, other.ID},
			CreatedBy:      current.ID,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := s.store.CreateConversation(conv); err != nil {
			if errors.Is(err, store.ErrConflict) {
				if existing, ferr := s.store.FindDirectConversation(current.ID, other.ID); ferr == nil {
					writeJSON(w, http.StatusOK, map[string]any{
						"conversation": s.dmConversationView(*existing, current.ID),
						"created":      false,
					})
					return
				}
			}
			s.writeError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"conversation": s.dmConversationView(*conv, current.ID),
			"created":      true,
		})
		return
	}
	title := strings.TrimSpace(req.Title)
	if utf8.RuneCountInString(title) > maxDMGroupTitleRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("title is too long (max %d characters)", maxDMGroupTitleRunes)))
		return
	}
	participantIDs := make([]string, 0, len(others)+1)
	participantIDs = append(participantIDs, current.ID)
	for _, other := range others {
		participantIDs = append(participantIDs, other.ID)
	}
	conv := &model.Conversation{
		ID:             model.NewID("conv"),
		Kind:           model.ConversationKindGroup,
		Title:          title,
		ParticipantIDs: participantIDs,
		CreatedBy:      current.ID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.store.CreateConversation(conv); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "dm", "conversation_id": conv.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"conversation": s.dmConversationView(*conv, current.ID),
		"created":      true,
	})
}

func (s *Server) dmConversationForMember(w http.ResponseWriter, r *http.Request, accountID string) (*model.Conversation, bool) {
	conv, err := s.store.GetConversation(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return nil, false
	}
	for _, pid := range conv.ParticipantIDs {
		if pid == accountID {
			return conv, true
		}
	}
	// Do not reveal conversations the caller is not part of.
	s.writeError(w, interop.ErrNotFound)
	return nil, false
}

func (s *Server) handleGetDMConversation(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	conv, ok := s.dmConversationForMember(w, r, current.ID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.dmConversationView(*conv, current.ID))
}

func (s *Server) handleListDMMessages(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	conv, ok := s.dmConversationForMember(w, r, current.ID)
	if !ok {
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	before := strings.TrimSpace(r.URL.Query().Get("before"))
	messages := s.store.ListDirectMessages(conv.ID, limit, before)
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": s.dmConversationView(*conv, current.ID),
		"messages":     messages,
		"count":        len(messages),
	})
}

func (s *Server) validateDMAttachments(raw []model.Attachment) ([]model.Attachment, error) {
	if len(raw) > maxDMAttachments {
		return nil, newInvalidInput(fmt.Sprintf("too many attachments (max %d)", maxDMAttachments))
	}
	out := make([]model.Attachment, 0, len(raw))
	for _, att := range raw {
		att.URL = strings.TrimSpace(att.URL)
		if att.URL == "" {
			return nil, newInvalidInput("attachment url is required")
		}
		if strings.HasPrefix(att.URL, "/media/") {
			id := strings.TrimPrefix(att.URL, "/media/")
			if id == "" || strings.ContainsAny(id, "/\\?#") {
				return nil, newInvalidInput("invalid media attachment URL")
			}
			if _, err := s.store.GetMedia(id); err != nil {
				return nil, newInvalidInput("attachment refers to unknown media")
			}
		} else {
			u, err := url.ParseRequestURI(att.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, newInvalidInput("attachment url must be http(s) or /media/{id}")
			}
		}
		att.Description = strings.TrimSpace(att.Description)
		if utf8.RuneCountInString(att.Description) > maxDMAttachmentDescRunes {
			return nil, newInvalidInput(fmt.Sprintf("attachment description is too long (max %d characters)", maxDMAttachmentDescRunes))
		}
		att.MediaType = strings.ToLower(strings.TrimSpace(att.MediaType))
		out = append(out, att)
	}
	return out, nil
}

func (s *Server) handleSendDMMessage(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	conv, ok := s.dmConversationForMember(w, r, current.ID)
	if !ok {
		return
	}
	var req struct {
		Content     string             `json:"content"`
		Attachments []model.Attachment `json:"attachments"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	content := strings.TrimSpace(req.Content)
	if utf8.RuneCountInString(content) > maxDMMessageRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("message is too long (max %d characters)", maxDMMessageRunes)))
		return
	}
	attachments, err := s.validateDMAttachments(req.Attachments)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if content == "" && len(attachments) == 0 {
		s.writeError(w, newInvalidInput("message content is empty"))
		return
	}
	now := s.clock().UTC()
	for _, pid := range conv.ParticipantIDs {
		if pid == current.ID {
			continue
		}
		acct, err := s.store.GetAccount(pid)
		if err != nil {
			continue
		}
		if s.isBlockedBetween(current.ID, model.AuthorFromAccount(acct)) {
			s.writeBlockedError(w)
			return
		}
	}
	msg := &model.DirectMessage{
		ID:             model.NewID("dmmsg"),
		ConversationID: conv.ID,
		SenderID:       current.ID,
		Sender:         model.AuthorFromAccount(current),
		Content:        content,
		Attachments:    attachments,
		CreatedAt:      now,
	}
	if err := s.store.AddDirectMessage(msg); err != nil {
		s.writeError(w, err)
		return
	}
	for _, pid := range conv.ParticipantIDs {
		if pid == current.ID {
			continue
		}
		s.store.AddNotification(&model.Notification{
			ID:             model.NewID("notif"),
			AccountID:      pid,
			Type:           model.NotificationDM,
			ConversationID: conv.ID,
			Actor:          model.AuthorFromAccount(current),
			Summary:        "sent you a direct message",
			CreatedAt:      now,
		})
	}
	updatedConv, err := s.store.GetConversation(conv.ID)
	if err != nil {
		updatedConv = conv
	}
	s.hub.publish("refresh", map[string]any{"topic": "dm", "conversation_id": conv.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"message":      msg,
		"conversation": s.dmConversationView(*updatedConv, current.ID),
	})
}

func (s *Server) handleMarkDMRead(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	conv, ok := s.dmConversationForMember(w, r, current.ID)
	if !ok {
		return
	}
	latestID := ""
	if latest, err := s.store.LatestDirectMessage(conv.ID); err == nil {
		latestID = latest.ID
	}
	if err := s.store.MarkConversationRead(conv.ID, current.ID, latestID); err != nil {
		s.writeError(w, err)
		return
	}
	updated, err := s.store.GetConversation(conv.ID)
	if err != nil {
		updated = conv
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversation": s.dmConversationView(*updated, current.ID),
	})
}

func (s *Server) handleDeleteDMMessage(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteDirectMessage(r.PathValue("id"), current.ID); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "dm"})
	w.WriteHeader(http.StatusNoContent)
}

// registerDMRoutes mounts the local direct-message endpoints.
func (s *Server) registerDMRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/dm/conversations", s.handleListDMConversations)
	mux.HandleFunc("POST /api/v1/dm/conversations", s.handleCreateDMConversation)
	mux.HandleFunc("GET /api/v1/dm/conversations/{id}", s.handleGetDMConversation)
	mux.HandleFunc("GET /api/v1/dm/conversations/{id}/messages", s.handleListDMMessages)
	mux.HandleFunc("POST /api/v1/dm/conversations/{id}/messages", s.handleSendDMMessage)
	mux.HandleFunc("POST /api/v1/dm/conversations/{id}/read", s.handleMarkDMRead)
	mux.HandleFunc("DELETE /api/v1/dm/messages/{id}", s.handleDeleteDMMessage)
}
