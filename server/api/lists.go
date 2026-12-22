package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxListsPerAccount      = 50
	maxListTitleRunes       = 40
	maxListDescriptionRunes = 200
)

type listView struct {
	model.UserList
	MemberCount      int                `json:"member_count"`
	Members          []model.ListMember `json:"members,omitempty"`
	ContainsMemberID string             `json:"contains_member_id,omitempty"`
}

func (s *Server) listView(l model.UserList, includeMembers bool) listView {
	members := s.store.ListListMembers(l.ID)
	v := listView{
		UserList:    l,
		MemberCount: len(members),
	}
	if includeMembers {
		v.Members = members
	}
	return v
}

func validateListTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", newInvalidInput("title is required")
	}
	if utf8.RuneCountInString(title) > maxListTitleRunes {
		return "", newInvalidInput(fmt.Sprintf("title is too long (max %d characters)", maxListTitleRunes))
	}
	return title, nil
}

func validateListDescription(raw string) (string, error) {
	desc := strings.TrimSpace(raw)
	if utf8.RuneCountInString(desc) > maxListDescriptionRunes {
		return "", newInvalidInput(fmt.Sprintf("description is too long (max %d characters)", maxListDescriptionRunes))
	}
	return desc, nil
}

func (s *Server) ownerList(w http.ResponseWriter, r *http.Request, accountID string) (*model.UserList, bool) {
	list, err := s.store.GetList(r.PathValue("id"))
	if err != nil || list.AccountID != accountID {
		s.writeError(w, interop.ErrNotFound)
		return nil, false
	}
	return list, true
}

func (s *Server) handleListLists(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	lists := s.store.ListLists(current.ID)
	q := r.URL.Query()
	var actor *model.Author
	if q.Get("actor_id") != "" || q.Get("actor_handle") != "" || q.Get("actor_local_account_id") != "" {
		actor = &model.Author{
			Protocol:       model.Protocol(strings.ToLower(strings.TrimSpace(q.Get("actor_protocol")))),
			ID:             strings.TrimSpace(q.Get("actor_id")),
			Handle:         strings.TrimSpace(q.Get("actor_handle")),
			LocalAccountID: strings.TrimSpace(q.Get("actor_local_account_id")),
		}
		if actor.Protocol == "" {
			actor.Protocol = model.ProtocolKnotia
		}
	}
	views := make([]listView, 0, len(lists))
	for _, l := range lists {
		v := s.listView(l, false)
		if actor != nil {
			if member := s.store.FindListMember(l.ID, *actor); member != nil {
				v.ContainsMemberID = member.ID
			}
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"lists": views, "count": len(views)})
}

func (s *Server) handleCreateList(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	title, err := validateListTitle(req.Title)
	if err != nil {
		s.writeError(w, err)
		return
	}
	desc, err := validateListDescription(req.Description)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if len(s.store.ListLists(current.ID)) >= maxListsPerAccount {
		s.writeError(w, newAPIError(http.StatusConflict, "conflict", fmt.Sprintf("too many lists (max %d)", maxListsPerAccount)))
		return
	}
	now := s.clock().UTC()
	list := &model.UserList{
		ID:          model.NewID("list"),
		AccountID:   current.ID,
		Title:       title,
		Description: desc,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateList(list); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "lists", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"list": s.listView(*list, true)})
}

func (s *Server) handleGetList(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	list, ok := s.ownerList(w, r, current.ID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": s.listView(*list, true)})
}

func (s *Server) handleUpdateList(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	list, ok := s.ownerList(w, r, current.ID)
	if !ok {
		return
	}
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.Title == nil && req.Description == nil {
		s.writeError(w, newInvalidInput("provide title and/or description"))
		return
	}
	if req.Title != nil {
		title, err := validateListTitle(*req.Title)
		if err != nil {
			s.writeError(w, err)
			return
		}
		list.Title = title
	}
	if req.Description != nil {
		desc, err := validateListDescription(*req.Description)
		if err != nil {
			s.writeError(w, err)
			return
		}
		list.Description = desc
	}
	list.UpdatedAt = s.clock().UTC()
	if err := s.store.SaveList(list); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "lists", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{"list": s.listView(*list, true)})
}

func (s *Server) handleDeleteList(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteList(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "lists", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

type listMemberRequest struct {
	Target         string `json:"target"`
	Protocol       string `json:"protocol"`
	ActorID        string `json:"actor_id"`
	LocalAccountID string `json:"local_account_id"`
	Handle         string `json:"handle"`
	DisplayName    string `json:"display_name"`
	AvatarURL      string `json:"avatar_url"`
	Instance       string `json:"instance"`
}

func (s *Server) resolveListAuthor(req listMemberRequest) (model.Author, bool) {
	author := model.Author{
		Protocol:       model.Protocol(strings.ToLower(strings.TrimSpace(req.Protocol))),
		ID:             strings.TrimSpace(req.ActorID),
		Handle:         strings.TrimSpace(req.Handle),
		DisplayName:    strings.TrimSpace(req.DisplayName),
		AvatarURL:      strings.TrimSpace(req.AvatarURL),
		Instance:       strings.TrimSpace(req.Instance),
		LocalAccountID: strings.TrimSpace(req.LocalAccountID),
	}
	if author.ID == "" && author.Handle == "" && author.LocalAccountID == "" && strings.TrimSpace(req.Target) != "" {
		raw := strings.TrimSpace(req.Target)
		parsed, err := s.resolver.Parse(raw)
		if err != nil {
			return author, false
		}
		author.Protocol = parsed.Protocol
		author.Handle = parsed.Handle
		author.Instance = parsed.Instance
		author.ID = parsed.Identifier
		if parsed.Handle != "" {
			author.ID = parsed.Handle
		}
		if parsed.Protocol == model.ProtocolKnotia {
			var acct *model.Account
			if strings.HasPrefix(parsed.Identifier, "urn:knotia:") {
				acct, _ = s.store.GetAccount(parsed.Identifier)
			} else {
				h := parsed.Handle
				if h == "" {
					h = parsed.Identifier
				}
				acct, _ = s.store.GetAccountByHandle(h)
			}
			if acct != nil {
				return model.AuthorFromAccount(acct), true
			}
		}
	}
	if author.Protocol == "" {
		author.Protocol = model.ProtocolKnotia
	}
	if author.LocalAccountID == "" && author.Protocol == model.ProtocolKnotia && author.ID != "" {
		if acct, err := s.store.GetAccount(author.ID); err == nil {
			author.LocalAccountID = acct.ID
		}
	}
	if author.LocalAccountID != "" {
		if acct, err := s.store.GetAccount(author.LocalAccountID); err == nil {
			author = model.AuthorFromAccount(acct)
		}
	} else if author.Protocol == model.ProtocolKnotia && author.ID == "" && author.Handle != "" {
		if acct, err := s.store.GetAccountByHandle(author.Handle); err == nil {
			author = model.AuthorFromAccount(acct)
		}
	}
	if author.ID == "" {
		author.ID = author.Handle
	}
	if author.ID == "" && author.Handle == "" {
		return author, false
	}
	return author, true
}

func (s *Server) handleAddListMember(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	list, ok := s.ownerList(w, r, current.ID)
	if !ok {
		return
	}
	var req listMemberRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	author, valid := s.resolveListAuthor(req)
	if !valid {
		s.writeError(w, newInvalidInput("actor_id or handle is required"))
		return
	}
	member := &model.ListMember{
		ID:        model.NewID("listmem"),
		ListID:    list.ID,
		Author:    author,
		CreatedAt: s.clock().UTC(),
	}
	created, err := s.store.AddListMember(member)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.writeError(w, newAPIError(http.StatusConflict, "conflict", fmt.Sprintf("too many members (max %d)", 500)))
			return
		}
		s.writeError(w, err)
		return
	}
	if !created {
		if existing := s.store.FindListMember(list.ID, author); existing != nil {
			writeJSON(w, http.StatusOK, map[string]any{"member": existing, "created": false})
			return
		}
	}
	s.hub.publish("refresh", map[string]any{"topic": "lists", "account_id": current.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"member": member, "created": true})
}

func (s *Server) handleRemoveListMember(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.RemoveListMember(current.ID, r.PathValue("id"), r.PathValue("memberId")); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "lists", "account_id": current.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTimeline(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	list, ok := s.ownerList(w, r, current.ID)
	if !ok {
		return
	}
	limit := queryInt(r, "limit", 50, 1, 200)
	members := s.store.ListListMembers(list.ID)
	memberKeys := make(map[string]bool)
	for _, member := range members {
		for _, key := range store.MemberAuthorKeys(member.Author) {
			memberKeys[key] = true
		}
	}
	posts := make([]model.Post, 0)
	if len(memberKeys) > 0 {
		for _, p := range s.store.ListTimeline(0, "") {
			matched := false
			for _, key := range store.MemberAuthorKeys(p.Author) {
				if memberKeys[key] {
					matched = true
					break
				}
			}
			if matched {
				posts = append(posts, p)
			}
		}
	}
	posts = s.filterPostsForViewer(posts, current.ID)
	if len(posts) > limit {
		posts = posts[:limit]
	}
	views := s.postViewsFor(posts, current.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"list":  s.listView(*list, false),
		"posts": views,
		"count": len(views),
	})
}

func (s *Server) registerListRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/lists", s.handleListLists)
	mux.HandleFunc("POST /api/v1/lists", s.handleCreateList)
	mux.HandleFunc("GET /api/v1/lists/{id}", s.handleGetList)
	mux.HandleFunc("PATCH /api/v1/lists/{id}", s.handleUpdateList)
	mux.HandleFunc("DELETE /api/v1/lists/{id}", s.handleDeleteList)
	mux.HandleFunc("POST /api/v1/lists/{id}/members", s.handleAddListMember)
	mux.HandleFunc("DELETE /api/v1/lists/{id}/members/{memberId}", s.handleRemoveListMember)
	mux.HandleFunc("GET /api/v1/lists/{id}/timeline", s.handleListTimeline)
}
