package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const maxNostrEventBody = 128 << 10

// handleNostrEvent accepts a client-signed Nostr event, verifies that its
// author pubkey matches a verified linked Nostr identity of the authenticated
// account, and broadcasts it to the configured relays. The server never sees
// or stores private keys.
func (s *Server) handleNostrEvent(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.nostrPub == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxNostrEventBody+1))
	if err != nil {
		s.writeError(w, fmt.Errorf("%w: could not read request body", interop.ErrInvalidInput))
		return
	}
	if len(body) > maxNostrEventBody {
		s.writeError(w, newAPIError(http.StatusRequestEntityTooLarge, "too_large", "Nostr event exceeds maximum size"))
		return
	}
	eventID, pubkey, err := s.nostrPub.ParseSignedEventInfo(body)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_event", err.Error()))
		return
	}
	matched := false
	for _, li := range s.store.ListIdentities(current.ID) {
		if li.Protocol != model.ProtocolNostr || !li.Verified {
			continue
		}
		if hexKey, err := s.nostrPub.IdentityPubKeyHex(r.Context(), li.Identifier); err == nil && strings.EqualFold(hexKey, pubkey) {
			matched = true
			break
		}
	}
	if !matched {
		s.writeError(w, newAPIError(http.StatusForbidden, "forbidden", "event pubkey is not a verified linked Nostr identity of the current account"))
		return
	}
	pubCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	accepted, total, err := s.nostrPub.PublishSignedEventInfo(pubCtx, body)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "relay_publish_failed", err.Error()))
		return
	}
	if s.recordNostrEventLocally(current.ID, body) {
		s.hub.publish("refresh", map[string]any{"topic": "interactions", "account_id": current.ID})
	}
	s.hub.publish("refresh", map[string]any{"topic": "nostr", "account_id": current.ID})
	writeJSON(w, http.StatusAccepted, map[string]any{
		"event_id":        eventID,
		"pubkey":          pubkey,
		"accepted_relays": accepted,
		"total_relays":    total,
	})
}

type localNostrEvent struct {
	ID        string     `json:"id"`
	PubKey    string     `json:"pubkey"`
	Kind      int        `json:"kind"`
	Content   string     `json:"content"`
	Tags      [][]string `json:"tags"`
	CreatedAt int64      `json:"created_at"`
}

// recordNostrEventLocally mirrors a successfully published client-signed
// reaction/repost event into the local store and applies NIP-09 kind 5
// deletions, so viewer state and counts update immediately without waiting
// for the next relay sync.
func (s *Server) recordNostrEventLocally(accountID string, raw []byte) bool {
	var ev localNostrEvent
	if err := json.Unmarshal(raw, &ev); err != nil || ev.ID == "" || ev.PubKey == "" {
		return false
	}
	switch ev.Kind {
	case 6, 7:
		targetID := firstNostrTag(ev.Tags, "e")
		if targetID == "" {
			return false
		}
		post := s.store.FindPostBySourceObjectID(model.ProtocolNostr, targetID)
		if post == nil {
			return false
		}
		createdAt := s.clock()
		if ev.CreatedAt > 0 {
			createdAt = time.Unix(ev.CreatedAt, 0).UTC()
		}
		rec := model.Reaction{
			ID: model.NewID("reaction"), PostID: post.ID,
			Actor: model.Author{
				Protocol: model.ProtocolNostr, ID: ev.PubKey, LocalAccountID: accountID,
			},
			Protocol:       model.ProtocolNostr,
			SourceObjectID: ev.ID,
			CreatedAt:      createdAt,
		}
		if ev.Kind == 6 {
			rec.Kind = model.ReactionKindRepost
			rec.OriginalKind = "kind6"
		} else {
			content := strings.TrimSpace(ev.Content)
			if content == "" || content == "+" || content == "❤" || content == "❤️" || content == "liked" {
				rec.Kind = model.ReactionKindLike
				rec.OriginalKind = "kind7"
			} else {
				rec.Kind = model.ReactionKindEmoji
				rec.Emoji = content
				rec.OriginalKind = "kind7:" + content
				rec.EmojiURL = nostrEmojiTagURL(ev.Tags, content)
			}
		}
		_, created := s.store.AddReaction(&rec)
		return created
	case 5:
		changed := false
		for _, tag := range ev.Tags {
			if len(tag) < 2 || tag[0] != "e" {
				continue
			}
			if s.store.RemoveReactionBySourceIDAndActor(tag[1], ev.PubKey) != nil {
				changed = true
			}
		}
		return changed
	}
	return false
}

func firstNostrTag(tags [][]string, name string) string {
	for _, tag := range tags {
		if len(tag) >= 2 && tag[0] == name && strings.TrimSpace(tag[1]) != "" {
			return strings.TrimSpace(tag[1])
		}
	}
	return ""
}

func nostrEmojiTagURL(tags [][]string, content string) string {
	short := strings.Trim(content, ":")
	if short == "" {
		return ""
	}
	for _, tag := range tags {
		if len(tag) >= 3 && tag[0] == "emoji" && strings.Trim(tag[1], ":") == short {
			return strings.TrimSpace(tag[2])
		}
	}
	return ""
}
