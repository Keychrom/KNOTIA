package knp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const maxInboxBody = 1 << 20

// Register mounts the KNP endpoints on mux.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/knotia", s.handleDiscovery)
	mux.HandleFunc("GET /knp/v1/keys/main", s.handleKey)
	mux.HandleFunc("POST /knp/v1/inbox", s.handleInbox)
	mux.HandleFunc("GET /knp/v1/users/{id}", s.handleUser)
	mux.HandleFunc("GET /knp/v1/objects/{id}", s.handleObject)
	mux.HandleFunc("GET /knp/v1/followers/{id}", s.handleFollowers)
}

func (s *Service) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	writeKNPJSON(w, http.StatusOK, s.Discovery())
}

func (s *Service) handleKey(w http.ResponseWriter, r *http.Request) {
	writeKNPJSON(w, http.StatusOK, s.KeyDocument())
}

// signatureKeyID extracts the keyId parameter from a request Signature header.
func signatureKeyID(header string) string {
	if params, err := ParseSignatureHeader(header); err == nil {
		return params["keyId"]
	}
	return ""
}

func (s *Service) handleInbox(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxInboxBody+1))
	if err != nil {
		writeKNPError(w, http.StatusBadRequest, "invalid_body", "could not read request body")
		return
	}
	if len(body) > maxInboxBody {
		writeKNPError(w, http.StatusRequestEntityTooLarge, "too_large", "activity exceeds maximum size")
		return
	}
	reqKeyID := signatureKeyID(r.Header.Get("Signature"))
	if err := VerifyRequest(r.Context(), r, body, s.client, s.clock()); err != nil {
		if errors.Is(err, ErrInvalidSignature) && reqKeyID != "" {
			// The sender may have rotated its key since our cache was filled.
			s.client.RefreshKey(reqKeyID)
			err = VerifyRequest(r.Context(), r, body, s.client, s.clock())
		}
		if err != nil {
			writeKNPError(w, http.StatusUnauthorized, "invalid_signature", err.Error())
			return
		}
	}

	var act Activity
	if err := json.Unmarshal(body, &act); err != nil {
		writeKNPError(w, http.StatusBadRequest, "invalid_activity", "malformed activity JSON")
		return
	}
	if act.ID == "" || act.Type == "" || act.Actor == "" {
		writeKNPError(w, http.StatusBadRequest, "invalid_activity", "activity requires id, type and actor")
		return
	}
	if err := VerifyActivitySignature(r.Context(), &act, s.client); err != nil {
		if errors.Is(err, ErrInvalidSignature) && act.Signature != nil && act.Signature.KeyID != "" {
			s.client.RefreshKey(act.Signature.KeyID)
			err = VerifyActivitySignature(r.Context(), &act, s.client)
		}
		if err != nil {
			writeKNPError(w, http.StatusUnauthorized, "invalid_activity_signature", err.Error())
			return
		}
	}
	if _, err := s.store.GetAccount(act.Actor); err == nil {
		writeKNPError(w, http.StatusBadRequest, "invalid_activity", "actor must be a remote account")
		return
	}

	keyID := ""
	if params, err := ParseSignatureHeader(r.Header.Get("Signature")); err == nil {
		keyID = params["keyId"]
	}
	fromDomain := s.client.senderDomain(r.Context(), keyID)
	if fromDomain != "" && !s.store.IsInstanceAllowed(fromDomain) {
		writeKNPError(w, http.StatusForbidden, "forbidden", "instance is blocked by federation policy")
		return
	}

	if s.alreadyProcessed(act.ID) {
		writeKNPJSON(w, http.StatusOK, map[string]any{"status": "duplicate", "activity": act.ID})
		return
	}
	if err := s.apply(r.Context(), &act, fromDomain); err != nil {
		switch {
		case errors.Is(err, ErrInvalidActivity):
			writeKNPError(w, http.StatusBadRequest, "invalid_activity", err.Error())
		case errors.Is(err, ErrNotFound):
			writeKNPError(w, http.StatusNotFound, "not_found", err.Error())
		case errors.Is(err, ErrForbidden):
			writeKNPError(w, http.StatusForbidden, "forbidden", err.Error())
		default:
			s.logger.Error("knp: apply activity failed", "type", act.Type, "id", act.ID, "err", err)
			writeKNPError(w, http.StatusInternalServerError, "internal_error", "failed to apply activity")
		}
		return
	}
	s.markProcessed(act.ID)
	writeKNPJSON(w, http.StatusOK, map[string]any{"status": "accepted", "activity": act.ID})
}

func (s *Service) handleUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var (
		account *model.Account
		err     error
	)
	if strings.HasPrefix(id, "urn:knotia:") {
		account, err = s.store.GetAccount(id)
	} else {
		account, err = s.store.GetAccountByHandle(id)
	}
	if err != nil {
		writeKNPError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	writeKNPJSON(w, http.StatusOK, ActorDocument{
		ID:          account.ID,
		Username:    account.Username,
		Handle:      account.Handle,
		DisplayName: account.DisplayName,
		Bio:         account.Bio,
		AvatarURL:   account.AvatarURL,
		PublicKey:   account.PublicKey,
		Instance:    s.domain,
		CreatedAt:   account.CreatedAt,
	})
}

func (s *Service) handleObject(w http.ResponseWriter, r *http.Request) {
	post, err := s.store.GetPost(r.PathValue("id"))
	if err != nil || post.Deleted || !s.isPublicLocalPost(post) {
		writeKNPError(w, http.StatusNotFound, "not_found", "object not found")
		return
	}
	writeKNPJSON(w, http.StatusOK, post)
}

// isPublicLocalPost guards the unauthenticated object endpoint: only public
// and unlisted posts hosted on this instance are served. Non-public posts are
// delivered to recipient inboxes instead of being publicly fetchable.
func (s *Service) isPublicLocalPost(post *model.Post) bool {
	if post.Source.Protocol != model.ProtocolKnotia || post.Author.LocalAccountID == "" {
		return false
	}
	if post.Source.SourceInstance != "" && post.Source.SourceInstance != s.domain {
		return false
	}
	return post.Visibility == model.VisibilityPublic || post.Visibility == model.VisibilityUnlisted
}

func (s *Service) handleFollowers(w http.ResponseWriter, r *http.Request) {
	account, err := s.store.GetAccount(r.PathValue("id"))
	if err != nil {
		writeKNPError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}
	query := r.URL.Query()
	limit := 100
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeKNPError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	offset := 0
	if raw := strings.TrimSpace(query.Get("offset")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeKNPError(w, http.StatusBadRequest, "invalid_offset", "offset must be a non-negative integer")
			return
		}
		offset = n
	}
	follows := s.store.ListFollowers(account.ID)
	items := make([]string, 0, len(follows))
	for _, f := range follows {
		items = append(items, f.Follower.ID)
	}
	sort.Strings(items)
	base := s.instanceURL + "/knp/v1/followers/" + account.ID

	// Incremental sync: return follower additions/removals since a timestamp.
	if rawSince := strings.TrimSpace(query.Get("since")); rawSince != "" {
		since, err := time.Parse(time.RFC3339, rawSince)
		if err != nil {
			writeKNPError(w, http.StatusBadRequest, "invalid_since", "since must be an RFC 3339 timestamp")
			return
		}
		changes := s.store.ListFollowChanges(account.ID, since)
		totalChanges := len(changes)
		page := make([]model.FollowChange, 0)
		if offset < len(changes) {
			end := offset + limit
			if end > len(changes) {
				end = len(changes)
			}
			page = changes[offset:end]
		}
		added := make([]string, 0)
		removed := make([]string, 0)
		for _, c := range page {
			if c.Removed {
				removed = append(removed, c.FollowerID)
			} else {
				added = append(added, c.FollowerID)
			}
		}
		resp := map[string]any{
			"id":         base,
			"type":       "OrderedCollection",
			"totalItems": len(items),
			"since":      since.UTC().Format(time.RFC3339),
			"until":      s.clock().UTC().Format(time.RFC3339),
			"items":      added,
			"added":      added,
			"removed":    removed,
			"offset":     offset,
			"limit":      limit,
		}
		if offset+len(page) < totalChanges {
			resp["next"] = fmt.Sprintf("%s?since=%s&limit=%d&offset=%d", base, url.QueryEscape(since.UTC().Format(time.RFC3339)), limit, offset+len(page))
		}
		writeKNPJSON(w, http.StatusOK, resp)
		return
	}

	total := len(items)
	page := make([]string, 0)
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		page = items[offset:end]
	}
	resp := map[string]any{
		"id":         base,
		"type":       "OrderedCollection",
		"totalItems": total,
		"items":      page,
		"offset":     offset,
		"limit":      limit,
	}
	if offset+len(page) < total {
		resp["next"] = fmt.Sprintf("%s?limit=%d&offset=%d", base, limit, offset+len(page))
	}
	writeKNPJSON(w, http.StatusOK, resp)
}

func writeKNPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeKNPError(w http.ResponseWriter, status int, code, message string) {
	writeKNPJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
