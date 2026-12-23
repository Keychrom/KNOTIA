package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// handleConcrntCommunities returns public Concrnt communities discovered on the
// configured servers (including long-standing ones such as Arrival Lounge).
func (s *Server) handleConcrntCommunities(w http.ResponseWriter, r *http.Request) {
	if s.concrntService == nil {
		writeJSON(w, http.StatusOK, map[string]any{"communities": []any{}, "count": 0})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	communities, err := s.concrntService.DiscoverCommunities(ctx)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "concrnt_discovery_failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"communities": communities, "count": len(communities)})
}

// handleConcrntCommit forwards a client-signed Concrnt document to the
// author's home server. The signing key stays in the client; Concrnt servers
// verify the signature and community policy.
func (s *Server) handleConcrntCommit(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.concrntService == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "Concrnt commit is not configured"))
		return
	}
	var req struct {
		SignedDocument json.RawMessage `json:"signed_document"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	sd := strings.TrimSpace(string(req.SignedDocument))
	if sd == "" || sd == "null" {
		s.writeError(w, newInvalidInput("signed_document is required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := s.concrntService.Commit(ctx, req.SignedDocument)
	if err != nil {
		switch {
		case errors.Is(err, adapter.ErrInvalidInput):
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", err.Error()))
		case errors.Is(err, interop.ErrInvalidInput):
			s.writeError(w, err)
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "concrnt_commit_failed", err.Error()))
		}
		return
	}
	ingestCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	var ingestedPost *model.Post
	if s.concrntIngester != nil {
		if signedConcrntDocumentKind(req.SignedDocument) == "delete" {
			removed, removeErr := s.concrntIngester.RemoveCommitted(ingestCtx, req.SignedDocument)
			if removeErr != nil {
				s.logger.Debug("concrnt: committed delete local cleanup failed", "err", removeErr)
			} else {
				ingestedPost = removed
			}
		} else {
			post, ingestErr := s.concrntIngester.IngestCommitted(ingestCtx, req.SignedDocument)
			if ingestErr != nil {
				s.logger.Debug("concrnt: committed post local ingest failed", "err", ingestErr)
			} else {
				ingestedPost = post
			}
		}
	}
	cancel()
	s.hub.publish("refresh", map[string]any{"topic": "concrnt", "account_id": current.ID})
	var signed any
	if json.Unmarshal(result, &signed) != nil {
		signed = string(result)
	}
	resp := map[string]any{"signed_document": signed}
	if ingestedPost != nil {
		if signedConcrntDocumentKind(req.SignedDocument) == "delete" {
			resp["removed_post_id"] = ingestedPost.ID
		} else {
			resp["post"] = s.postViewFor(*ingestedPost, current.ID)
		}
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func signedConcrntDocumentKind(raw json.RawMessage) string {
	var envelope struct {
		Document string `json:"document"`
	}
	if json.Unmarshal(raw, &envelope) != nil || strings.TrimSpace(envelope.Document) == "" {
		return ""
	}
	var doc struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal([]byte(envelope.Document), &doc) != nil {
		return ""
	}
	return strings.TrimSpace(doc.Kind)
}
