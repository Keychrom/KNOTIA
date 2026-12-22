package api

import (
	"errors"
	"io"
	"net/http"

	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/interop"
)

const maxWebSubPushBytes = 2 << 20 // 2 MiB

// handleWebSubCallbackVerify answers WebSub verification requests from hubs.
// It is intentionally unauthenticated: the unguessable callback token in the
// path identifies the subscription.
func (s *Server) handleWebSubCallbackVerify(w http.ResponseWriter, r *http.Request) {
	if s.feeds == nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	q := r.URL.Query()
	challenge := q.Get("hub.challenge")
	err := s.feeds.VerifyWebSub(
		r.PathValue("token"),
		q.Get("hub.mode"),
		q.Get("hub.topic"),
		challenge,
	)
	if err != nil {
		switch {
		case errors.Is(err, feedssvc.ErrWebSubNotFound):
			s.writeError(w, interop.ErrNotFound)
		case errors.Is(err, feedssvc.ErrWebSubInvalid):
			s.writeError(w, newInvalidInput(err.Error()))
		default:
			s.writeError(w, err)
		}
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(challenge))
}

// handleWebSubCallbackPush receives a signed feed push from a WebSub hub.
func (s *Server) handleWebSubCallbackPush(w http.ResponseWriter, r *http.Request) {
	if s.feeds == nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebSubPushBytes+1))
	if err != nil {
		s.writeError(w, newInvalidInput("could not read WebSub body"))
		return
	}
	if len(body) > maxWebSubPushBytes {
		s.writeError(w, newAPIError(http.StatusRequestEntityTooLarge, "payload_too_large", "WebSub payload is too large"))
		return
	}
	err = s.feeds.HandleWebSubPush(r.PathValue("token"), r.Header.Get("X-Hub-Signature"), body)
	if err != nil {
		switch {
		case errors.Is(err, feedssvc.ErrWebSubNotFound):
			s.writeError(w, interop.ErrNotFound)
		case errors.Is(err, feedssvc.ErrWebSubUnauthorized):
			s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_signature", "invalid WebSub signature"))
		case errors.Is(err, feedssvc.ErrWebSubInvalid):
			s.writeError(w, newInvalidInput(err.Error()))
		default:
			s.writeError(w, err)
		}
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "feeds"})
	s.hub.publish("refresh", map[string]any{"topic": "posts"})
	w.WriteHeader(http.StatusNoContent)
}
