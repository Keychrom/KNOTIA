package apub

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

const maxInboxBody = 1 << 20

// Register mounts the ActivityPub endpoints on mux.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/webfinger", s.handleWebFinger)
	mux.HandleFunc("GET /users/{username}", s.handleActor)
	mux.HandleFunc("POST /users/{username}/inbox", s.handleInbox)
	mux.HandleFunc("GET /users/{username}/outbox", s.handleOutbox)
	mux.HandleFunc("GET /users/{username}/followers", s.handleFollowers)
	mux.HandleFunc("GET /users/{username}/following", s.handleFollowing)
	mux.HandleFunc("GET /ap/objects/{id}", s.handleObject)
	mux.HandleFunc("GET /ap/media", s.handleMedia)
}

func (s *Service) handleWebFinger(w http.ResponseWriter, r *http.Request) {
	resource := strings.TrimSpace(r.URL.Query().Get("resource"))
	resource = strings.TrimPrefix(resource, "acct:")
	resource = strings.TrimPrefix(resource, "@")
	parts := strings.Split(resource, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		writeError(w, http.StatusBadRequest, "invalid_resource", "resource must be acct:user@domain")
		return
	}
	username, host := parts[0], strings.ToLower(parts[1])
	if host != s.domain {
		writeError(w, http.StatusNotFound, "not_found", "unknown domain")
		return
	}
	account, err := s.store.GetAccountByUsername(username)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	actorURL := s.actorURL(account)
	writeJSON(w, http.StatusOK, WebFingerDocument{
		Subject: "acct:" + account.Username + "@" + s.domain,
		Links: []WebFingerLink{
			{Rel: "self", Type: "application/activity+json", Href: actorURL},
			{Rel: "http://webfinger.net/rel/profile-page", Type: "text/html", Href: actorURL},
		},
	})
}

func (s *Service) handleActor(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccountByUsername(r.PathValue("username"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	doc, err := s.ActorDocument(account)
	if err != nil {
		s.logger.Error("apub: build actor document failed", "account", account.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not build actor")
		return
	}
	writeAPJSON(w, http.StatusOK, doc)
}

type noteDocument struct {
	Context string `json:"@context"`
	Note
}

func (s *Service) handleObject(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted || post.Source.Protocol != model.ProtocolKnotia || post.Author.LocalAccountID == "" {
		writeError(w, http.StatusNotFound, "not_found", "object not found")
		return
	}
	if post.Visibility != model.VisibilityPublic && post.Visibility != model.VisibilityUnlisted {
		writeError(w, http.StatusNotFound, "not_found", "object not found")
		return
	}
	account, err := s.store.GetAccount(post.Author.LocalAccountID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "object not found")
		return
	}
	note, to, cc := s.noteForPost(account, *post)
	note.To, note.CC = to, cc
	writeAPJSON(w, http.StatusOK, noteDocument{Context: ASContext, Note: note})
}

func (s *Service) handleOutbox(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccountByUsername(r.PathValue("username"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	posts := s.store.ListPostsByAuthor(account.ID, 50)
	items := make([]Activity, 0, len(posts))
	for _, post := range posts {
		if post.Source.Protocol != model.ProtocolKnotia || post.Author.LocalAccountID != account.ID {
			continue
		}
		if post.Visibility != model.VisibilityPublic && post.Visibility != model.VisibilityUnlisted {
			continue
		}
		items = append(items, s.createActivityForPost(account, post))
		if len(items) >= 20 {
			break
		}
	}
	writeAPJSON(w, http.StatusOK, map[string]any{
		"@context":     ASContext,
		"id":           s.outboxURL(account),
		"type":         "OrderedCollection",
		"totalItems":   len(items),
		"orderedItems": items,
	})
}

func (s *Service) handleFollowers(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccountByUsername(r.PathValue("username"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	follows := s.store.ListFollowers(account.ID)
	items := make([]string, 0, len(follows))
	for _, f := range follows {
		items = append(items, f.Follower.ID)
	}
	writeCollection(w, s.followersURL(account), items)
}

func (s *Service) handleFollowing(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccountByUsername(r.PathValue("username"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	follows := s.store.ListFollowing(account.ID)
	items := make([]string, 0, len(follows))
	for _, f := range follows {
		items = append(items, f.Followee.ID)
	}
	writeCollection(w, s.followingURL(account), items)
}

func writeCollection(w http.ResponseWriter, id string, items []string) {
	writeAPJSON(w, http.StatusOK, map[string]any{
		"@context":     ASContext,
		"id":           id,
		"type":         "OrderedCollection",
		"totalItems":   len(items),
		"orderedItems": items,
	})
}

func (s *Service) handleInbox(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccountByUsername(r.PathValue("username"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxInboxBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "could not read request body")
		return
	}
	if len(body) > maxInboxBody {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "activity exceeds maximum size")
		return
	}
	if err := VerifyRequest(r.Context(), r, body, s, s.clock()); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_signature", err.Error())
		return
	}
	params, _ := ParseSignatureHeader(r.Header.Get("Signature"))
	keyActor := params["keyId"]
	if i := strings.Index(keyActor, "#"); i >= 0 {
		keyActor = keyActor[:i]
	}

	var act Activity
	if err := json.Unmarshal(body, &act); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_activity", "malformed activity JSON")
		return
	}
	if act.ID == "" || act.Type == "" || act.Actor == "" {
		writeError(w, http.StatusBadRequest, "invalid_activity", "activity requires id, type and actor")
		return
	}
	forwardedByRelay := false
	relaySigned := false
	if keyActor != "" && keyActor != act.Actor {
		if s.isEnabledRelayActor(r.Context(), keyActor) {
			if host := HostFromURL(keyActor); host != "" && !s.store.IsInstanceAllowed(host) {
				writeError(w, http.StatusForbidden, "forbidden", "relay instance is blocked by federation policy")
				return
			}
			forwardedByRelay = true
			relaySigned = true
		} else {
			writeError(w, http.StatusUnauthorized, "invalid_signature", "signing key does not belong to activity actor")
			return
		}
	} else if keyActor != "" && s.isEnabledRelayActor(r.Context(), act.Actor) {
		relaySigned = true
	}
	remote, err := s.fetchActor(r.Context(), act.Actor)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_actor", err.Error())
		return
	}
	if host := HostFromURL(act.Actor); host != "" && !s.store.IsInstanceAllowed(host) {
		writeError(w, http.StatusForbidden, "forbidden", "instance is blocked by federation policy")
		return
	}
	if s.alreadyProcessed(act.ID) {
		writeAPJSON(w, http.StatusAccepted, map[string]any{"status": "duplicate", "activity": act.ID})
		return
	}
	// A relay may accept our Follow subscription with an Accept activity.
	if act.Type == "Accept" && relaySigned {
		matched := s.handleRelayAccept(&act)
		s.markProcessed(act.ID)
		writeAPJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "activity": act.ID, "relay_accept": matched})
		return
	}
	// Relays using the LitePub/FEP-1b12 style wrap the original activity or
	// note in a relay-authored Announce. Dereference and ingest those objects.
	if act.Type == "Announce" && relaySigned {
		if err := s.applyRelayedAnnounce(r.Context(), &act); err != nil {
			s.logger.Warn("apub: relayed announce failed", "id", act.ID, "err", err)
		}
		s.markProcessed(act.ID)
		writeAPJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "activity": act.ID, "forwarded": forwardedByRelay})
		return
	}
	if err := s.apply(r.Context(), &act, remote); err != nil {
		switch {
		case errors.Is(err, ErrInvalidActivity):
			writeError(w, http.StatusBadRequest, "invalid_activity", err.Error())
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", err.Error())
		case errors.Is(err, ErrForbidden):
			writeError(w, http.StatusForbidden, "forbidden", err.Error())
		default:
			s.logger.Error("apub: apply activity failed", "type", act.Type, "id", act.ID, "account", account.ID, "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to apply activity")
		}
		return
	}
	s.markProcessed(act.ID)
	writeAPJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "activity": act.ID})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/activity+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
