package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxDisplayNameLen      = 80
	maxBioLen              = 500
	maxAvatarURLLen        = 500
	maxProfileLinks        = 5
	maxProfileLinkLabelLen = 30
	maxProfileLinkURLLen   = 500
)

// normalizeProfileLinks validates and trims profile links. Completely empty
// rows are dropped so form drafts can be submitted cleanly.
func normalizeProfileLinks(raw []model.ProfileLink) ([]model.ProfileLink, error) {
	if len(raw) > maxProfileLinks {
		return nil, newInvalidInput(fmt.Sprintf("too many profile links (max %d)", maxProfileLinks))
	}
	out := make([]model.ProfileLink, 0, len(raw))
	seen := make(map[string]bool)
	for i, item := range raw {
		label := strings.TrimSpace(item.Label)
		rawURL := strings.TrimSpace(item.URL)
		if label == "" && rawURL == "" {
			continue
		}
		if label == "" {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].label is required", i))
		}
		if rawURL == "" {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].url is required", i))
		}
		if utf8.RuneCountInString(label) > maxProfileLinkLabelLen {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].label is too long (max %d characters)", i, maxProfileLinkLabelLen))
		}
		if len(rawURL) > maxProfileLinkURLLen {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].url is too long (max %d characters)", i, maxProfileLinkURLLen))
		}
		u, err := url.ParseRequestURI(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].url must be an http(s) URL", i))
		}
		key := strings.ToLower(rawURL)
		if seen[key] {
			return nil, newInvalidInput(fmt.Sprintf("links[%d].url is duplicated", i))
		}
		seen[key] = true
		out = append(out, model.ProfileLink{Label: label, URL: rawURL})
	}
	return out, nil
}

func sameProfileLinks(a, b []model.ProfileLink) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Label != b[i].Label || a[i].URL != b[i].URL {
			return false
		}
	}
	return true
}

// handleUpdateProfile updates the authenticated account's profile fields.
// Omitted fields keep their current values.
func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		DisplayName *string              `json:"display_name"`
		Bio         *string              `json:"bio"`
		AvatarURL   *string              `json:"avatar_url"`
		HeaderURL   *string              `json:"header_url"`
		Links       *[]model.ProfileLink `json:"links"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	displayName := current.DisplayName
	bio := current.Bio
	avatarURL := current.AvatarURL
	headerURL := current.HeaderURL
	links := append([]model.ProfileLink(nil), current.Links...)
	if req.DisplayName != nil {
		displayName = strings.TrimSpace(*req.DisplayName)
		if displayName == "" {
			displayName = current.Username
		}
		if utf8.RuneCountInString(displayName) > maxDisplayNameLen {
			s.writeError(w, newInvalidInput("display_name is too long (max 80 characters)"))
			return
		}
	}
	if req.Bio != nil {
		bio = strings.TrimSpace(*req.Bio)
		if utf8.RuneCountInString(bio) > maxBioLen {
			s.writeError(w, newInvalidInput("bio is too long (max 500 characters)"))
			return
		}
	}
	if req.AvatarURL != nil {
		validated, err := s.validateAvatarURL(strings.TrimSpace(*req.AvatarURL))
		if err != nil {
			s.writeError(w, err)
			return
		}
		avatarURL = validated
	}
	if req.HeaderURL != nil {
		validated, herr := s.validateAvatarURL(strings.TrimSpace(*req.HeaderURL))
		if herr != nil {
			s.writeError(w, newInvalidInput("header_url is invalid: "+herr.Error()))
			return
		}
		headerURL = validated
	}
	if req.Links != nil {
		normalized, lerr := normalizeProfileLinks(*req.Links)
		if lerr != nil {
			s.writeError(w, lerr)
			return
		}
		links = normalized
	}
	updated, err := s.store.UpdateAccountProfile(current.ID, displayName, bio, avatarURL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if req.HeaderURL != nil {
		updated, err = s.store.UpdateAccountHeader(current.ID, headerURL)
		if err != nil {
			s.writeError(w, err)
			return
		}
	}
	if req.Links != nil {
		updated, err = s.store.UpdateAccountLinks(current.ID, links)
		if err != nil {
			s.writeError(w, err)
			return
		}
	}
	s.hub.publish("refresh", map[string]any{"topic": "accounts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, s.accountView(updated))
}

// handleSetPinnedPost pins or unpins one of the current account's native posts.
func (s *Server) handleSetPinnedPost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		PostID string `json:"post_id"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	postID := strings.TrimSpace(req.PostID)
	if postID != "" {
		post, err := s.store.GetPost(postID)
		if err != nil || post.Deleted || post.Author.LocalAccountID != current.ID {
			s.writeError(w, newInvalidInput("post_id must be one of your own posts"))
			return
		}
	}
	updated, err := s.store.SetAccountPinnedPost(current.ID, postID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "accounts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, s.accountView(updated))
}

func (s *Server) validateAvatarURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) > maxAvatarURLLen {
		return "", newInvalidInput("avatar_url is too long")
	}
	if strings.HasPrefix(raw, "/media/") {
		id := strings.TrimPrefix(raw, "/media/")
		if id == "" || strings.ContainsAny(id, "/\\?#") {
			return "", newInvalidInput("avatar_url is not a valid media URL")
		}
		if _, err := s.store.GetMedia(id); err != nil {
			return "", newInvalidInput("avatar_url refers to unknown media")
		}
		return raw, nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", newInvalidInput("avatar_url must be an http(s) URL or an uploaded /media/ URL")
	}
	return raw, nil
}

func newInvalidInput(message string) error {
	return fmt.Errorf("%w: %s", interop.ErrInvalidInput, message)
}

// handleEditPost updates the content, content warning or attachments of an
// own native post and propagates the update to federated followers.
func (s *Server) handleEditPost(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.rejectMovedAccount(w, current) {
		return
	}
	var req struct {
		Content        string              `json:"content"`
		ContentWarning *string             `json:"content_warning"`
		Attachments    *[]model.Attachment `json:"attachments"`
		Poll           *struct {
			Options   []string `json:"options"`
			Multiple  bool     `json:"multiple"`
			ExpiresIn int      `json:"expires_in"`
			Close     bool     `json:"close"`
		} `json:"poll"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if s.editWindow > 0 {
		existing, err := s.store.GetPost(r.PathValue("id"))
		if err != nil {
			s.writeError(w, err)
			return
		}
		if existing.Deleted {
			s.writeError(w, interop.ErrNotFound)
			return
		}
		if existing.Author.LocalAccountID == current.ID && s.clock().Sub(existing.CreatedAt) > s.editWindow {
			s.writeError(w, newAPIError(http.StatusForbidden, "edit_window_expired", "post edit window has expired"))
			return
		}
	}
	var pollEdit *model.Poll
	if req.Poll != nil {
		existing, err := s.store.GetPost(r.PathValue("id"))
		if err != nil {
			s.writeError(w, err)
			return
		}
		if existing.Deleted {
			s.writeError(w, interop.ErrNotFound)
			return
		}
		now := s.clock().UTC()
		if req.Poll.Close {
			if existing.Poll == nil {
				s.writeError(w, newInvalidInput("post has no poll"))
				return
			}
			copyPoll := *existing.Poll
			copyPoll.Options = append([]model.PollOption(nil), existing.Poll.Options...)
			if copyPoll.ExpiresAt == nil || copyPoll.ExpiresAt.After(now) {
				copyPoll.ExpiresAt = &now
			}
			pollEdit = &copyPoll
		} else {
			if existing.Poll != nil && existing.Poll.TotalVotes() > 0 {
				s.writeError(w, newInvalidInput("poll cannot be changed after votes; close it instead"))
				return
			}
			built, err := buildPoll(&pollRequest{
				Options:   req.Poll.Options,
				Multiple:  req.Poll.Multiple,
				ExpiresIn: req.Poll.ExpiresIn,
			}, now)
			if err != nil {
				s.writeError(w, err)
				return
			}
			if existing.Poll != nil {
				built.ID = existing.Poll.ID
				built.CreatedAt = existing.Poll.CreatedAt
			}
			pollEdit = built
		}
	}
	res, err := s.router.EditPost(r.Context(), current.ID, r.PathValue("id"), interop.EditInput{
		Content:        req.Content,
		ContentWarning: req.ContentWarning,
		Attachments:    req.Attachments,
		Poll:           pollEdit,
	})
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"post":       s.postViewFor(res.Post, current.ID),
		"deliveries": res.Deliveries,
	})
}

// Small wrappers so media.go does not need to import interop for sentinel
// errors (keeps error mapping identical to the rest of the API).
func interopNotFound() error  { return interop.ErrNotFound }
func interopForbidden() error { return interop.ErrForbidden }
