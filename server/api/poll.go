package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	minPollOptions     = 2
	maxPollOptions     = 4
	maxPollOptionRunes = 80
	maxPollDuration    = 30 * 24 * time.Hour
	minPollDuration    = time.Minute
)

type pollRequest struct {
	Options   []string `json:"options"`
	Multiple  bool     `json:"multiple"`
	ExpiresIn int      `json:"expires_in"` // seconds; 0 means no expiry
}

// buildPoll validates a poll creation request and builds the model poll.
func buildPoll(req *pollRequest, now time.Time) (*model.Poll, error) {
	if req == nil {
		return nil, nil
	}
	if len(req.Options) < minPollOptions || len(req.Options) > maxPollOptions {
		return nil, newInvalidInput(fmt.Sprintf("a poll needs %d to %d options", minPollOptions, maxPollOptions))
	}
	poll := &model.Poll{
		ID:        model.NewID("poll"),
		Multiple:  req.Multiple,
		CreatedAt: now,
	}
	seen := make(map[string]bool, len(req.Options))
	for _, raw := range req.Options {
		text := strings.TrimSpace(raw)
		if text == "" {
			return nil, newInvalidInput("poll options must not be empty")
		}
		if utf8.RuneCountInString(text) > maxPollOptionRunes {
			return nil, newInvalidInput(fmt.Sprintf("poll options are limited to %d characters", maxPollOptionRunes))
		}
		key := strings.ToLower(text)
		if seen[key] {
			return nil, newInvalidInput("poll options must be unique")
		}
		seen[key] = true
		poll.Options = append(poll.Options, model.PollOption{
			ID:   model.NewID("opt"),
			Text: text,
		})
	}
	if req.ExpiresIn < 0 {
		return nil, newInvalidInput("poll expires_in must not be negative")
	}
	if req.ExpiresIn > 0 {
		d := time.Duration(req.ExpiresIn) * time.Second
		if d < minPollDuration || d > maxPollDuration {
			return nil, newInvalidInput("poll duration must be between 1 minute and 30 days")
		}
		expires := now.Add(d)
		poll.ExpiresAt = &expires
	}
	return poll, nil
}

// handleVotePoll records a single ballot for the authenticated account and
// returns the updated post with poll results.
func (s *Server) handleVotePoll(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if post.Deleted {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if s.isBlockedBetween(current.ID, post.Author) {
		s.writeBlockedError(w)
		return
	}
	if post.Poll == nil {
		s.writeError(w, newInvalidInput("post has no poll"))
		return
	}
	var req struct {
		OptionIDs []string `json:"option_ids"`
		OptionID  string   `json:"option_id"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	now := s.clock().UTC()
	if post.Poll.Expired(now) {
		s.writeError(w, newAPIError(http.StatusConflict, "poll_closed", "this poll has ended"))
		return
	}
	if len(s.store.PollVotes(post.ID, current.ID)) > 0 {
		s.writeError(w, newAPIError(http.StatusConflict, "already_voted", "you have already voted in this poll"))
		return
	}
	rawIDs := append([]string(nil), req.OptionIDs...)
	if req.OptionID != "" {
		rawIDs = append(rawIDs, req.OptionID)
	}
	optionIDs := make([]string, 0, len(rawIDs))
	seen := make(map[string]bool, len(rawIDs))
	for _, id := range rawIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		optionIDs = append(optionIDs, id)
	}
	if len(optionIDs) == 0 {
		s.writeError(w, newInvalidInput("option_ids is required"))
		return
	}
	if !post.Poll.Multiple && len(optionIDs) != 1 {
		s.writeError(w, newInvalidInput("this poll accepts a single choice"))
		return
	}
	valid := make(map[string]bool, len(post.Poll.Options))
	for _, opt := range post.Poll.Options {
		valid[opt.ID] = true
	}
	for _, id := range optionIDs {
		if !valid[id] {
			s.writeError(w, newInvalidInput("unknown poll option"))
			return
		}
	}
	res, err := s.router.VotePoll(r.Context(), current.ID, post.ID, optionIDs)
	if err != nil {
		if errors.Is(err, store.ErrConflict) || errors.Is(err, interop.ErrConflict) {
			s.writeError(w, newAPIError(http.StatusConflict, "already_voted", "you have already voted in this poll"))
			return
		}
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, interop.ErrNotFound) {
			s.writeError(w, newInvalidInput("unknown poll option"))
			return
		}
		s.writeError(w, err)
		return
	}
	if post.Author.LocalAccountID != "" && post.Author.LocalAccountID != current.ID {
		s.store.AddNotification(&model.Notification{
			ID:        model.NewID("notif"),
			AccountID: post.Author.LocalAccountID,
			Type:      "poll_vote",
			PostID:    post.ID,
			Actor:     model.AuthorFromAccount(current),
			Summary:   "voted in your poll",
			CreatedAt: now,
		})
	}
	s.hub.publish("refresh", map[string]any{"topic": "posts", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{
		"post":       s.postViewFor(res.Post, current.ID),
		"deliveries": res.Deliveries,
	})
}
