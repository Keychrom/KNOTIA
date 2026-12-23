package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const atprotoOAuthScope = "atproto transition:generic"

// ATProtoSessionInspector reports an account's in-memory PDS session state.
type ATProtoSessionInspector interface {
	SessionInfo(accountID string) (did, handle, pds string, ok bool)
}

// ATProtoSessionMethodInspector optionally reports how the session was
// created ("oauth" or "password").
type ATProtoSessionMethodInspector interface {
	SessionAuthMethod(accountID string) string
}

// ATProtoSessionPersistenceInspector optionally reports whether OAuth
// sessions survive restarts.
type ATProtoSessionPersistenceInspector interface {
	PersistSessionsEnabled() bool
	SessionPersisted(accountID string) bool
}

// ATProtoOAuthManager implements the AT Protocol OAuth (DPoP + PKCE + PAR)
// flow (implemented by adapters/atproto).
type ATProtoOAuthManager interface {
	StartOAuth(ctx context.Context, accountID, identifier, clientID, redirectURI string) (authorizeURL, state string, err error)
	FinishOAuth(ctx context.Context, state, code, iss string) (accountID, did, handle, pds string, err error)
}

// handleATProtoSessionStatus reports whether the current account has an
// in-memory AT Protocol PDS session. Tokens are never returned.
func (s *Server) handleATProtoSessionStatus(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	resp := map[string]any{
		"connected":       false,
		"oauth_available": s.atprotoOAuthAvailable(r),
	}
	if inspector, ok := s.atprotoSessions.(ATProtoSessionInspector); ok {
		if did, handle, pds, connected := inspector.SessionInfo(current.ID); connected {
			resp = map[string]any{
				"connected":       true,
				"did":             did,
				"handle":          handle,
				"pds":             pds,
				"oauth_available": s.atprotoOAuthAvailable(r),
			}
			if methodInspector, ok := s.atprotoSessions.(ATProtoSessionMethodInspector); ok {
				if method := methodInspector.SessionAuthMethod(current.ID); method != "" {
					resp["auth_method"] = method
				}
			}
		}
	}
	if persistence, ok := s.atprotoSessions.(ATProtoSessionPersistenceInspector); ok {
		enabled := persistence.PersistSessionsEnabled()
		resp["persist_enabled"] = enabled
		if connected, _ := resp["connected"].(bool); connected {
			resp["persisted"] = enabled && persistence.SessionPersisted(current.ID)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleATProtoSession logs an account into its AT Protocol PDS with an app
// password. Tokens stay in server memory (never returned or persisted). A
// successful PDS login proves control of the account, so a verified linked
// identity is created automatically when none matches yet.
func (s *Server) handleATProtoSession(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.atprotoSessions == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	var req struct {
		Identifier  string `json:"identifier"`
		AppPassword string `json:"app_password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	req.Identifier = strings.TrimPrefix(strings.TrimSpace(req.Identifier), "@")
	if req.Identifier == "" || req.AppPassword == "" {
		s.writeError(w, fmt.Errorf("%w: identifier and app_password are required", interop.ErrInvalidInput))
		return
	}
	did, handle, pds, err := s.atprotoSessions.CreateSession(r.Context(), current.ID, req.Identifier, req.AppPassword)
	if err != nil {
		switch {
		case errors.Is(err, adapter.ErrUnauthorized):
			s.writeError(w, newAPIError(http.StatusUnauthorized, "atproto_auth_failed", err.Error()))
		case errors.Is(err, adapter.ErrNotFound):
			s.writeError(w, newAPIError(http.StatusBadRequest, "atproto_identity_not_found", err.Error()))
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "atproto_session_failed", err.Error()))
		}
		return
	}
	if err := s.ensureATProtoLinkedIdentity(current.ID, did, handle, "atproto-password"); err != nil {
		s.atprotoSessions.DeleteSession(current.ID)
		s.writeError(w, err)
		return
	}
	s.audit(current, "atproto.login", "method", "password", "")
	writeJSON(w, http.StatusOK, map[string]any{"did": did, "handle": handle, "pds": pds})
	s.hub.publish("refresh", map[string]any{"topic": "atproto", "account_id": current.ID})
}

// handleATProtoSessionDelete logs the current account out of its PDS session.
func (s *Server) handleATProtoSessionDelete(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.atprotoSessions == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	s.atprotoSessions.DeleteSession(current.ID)
	s.audit(current, "atproto.logout", "account", current.ID, "")
	s.hub.publish("refresh", map[string]any{"topic": "atproto", "account_id": current.ID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleATProtoOAuthClientMetadata serves the public client metadata document
// referenced by the AT Protocol OAuth client_id URL.
func (s *Server) handleATProtoOAuthClientMetadata(w http.ResponseWriter, r *http.Request) {
	base := s.atprotoOAuthBaseURL(r)
	clientID, redirectURI, err := atprotoOAuthClientConfig(base)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "atproto_oauth_unavailable", err.Error()))
		return
	}
	w.Header().Set("Cache-Control", "max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{
		"client_id":                  clientID,
		"client_name":                "KNOTIA",
		"client_uri":                 base,
		"redirect_uris":              []string{redirectURI},
		"scope":                      atprotoOAuthScope,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"application_type":           "web",
		"dpop_bound_access_tokens":   true,
	})
}

// handleATProtoOAuthStart begins the Bluesky / AT Protocol OAuth flow for the
// given handle or DID. The browser is sent to the returned authorize_url.
func (s *Server) handleATProtoOAuthStart(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.atprotoSessions == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	oauth, ok := s.atprotoSessions.(ATProtoOAuthManager)
	if !ok {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	var req struct {
		Identifier string `json:"identifier"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	identifier := strings.TrimPrefix(strings.TrimSpace(req.Identifier), "@")
	if identifier == "" {
		s.writeError(w, fmt.Errorf("%w: identifier is required", interop.ErrInvalidInput))
		return
	}
	clientID, redirectURI, err := atprotoOAuthClientConfig(s.atprotoOAuthBaseURL(r))
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "atproto_oauth_unavailable", err.Error()))
		return
	}
	authorizeURL, _, err := oauth.StartOAuth(r.Context(), current.ID, identifier, clientID, redirectURI)
	if err != nil {
		s.logger.Warn("atproto oauth start failed", "account", current.ID, "err", err)
		switch {
		case errors.Is(err, adapter.ErrInvalidInput):
			s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", err.Error()))
		case errors.Is(err, adapter.ErrNotFound):
			s.writeError(w, newAPIError(http.StatusBadRequest, "atproto_identity_not_found", "AT Protocol のハンドルまたは DID を解決できませんでした"))
		default:
			s.writeError(w, newAPIError(http.StatusBadGateway, "atproto_oauth_failed", err.Error()))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authorize_url": authorizeURL})
}

// handleATProtoOAuthCallback finishes the OAuth flow, stores the DPoP-bound
// session in memory, and auto-links the verified AT Protocol identity.
func (s *Server) handleATProtoOAuthCallback(w http.ResponseWriter, r *http.Request) {
	oauth, ok := s.atprotoSessions.(ATProtoOAuthManager)
	if !ok {
		s.respondATProtoOAuth(w, r, "error", "AT Protocol OAuth は設定されていません")
		return
	}
	q := r.URL.Query()
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		msg := strings.TrimSpace(q.Get("error_description"))
		if msg == "" {
			msg = errCode
		}
		s.respondATProtoOAuth(w, r, "error", msg)
		return
	}
	accountID, did, handle, _, err := oauth.FinishOAuth(r.Context(), q.Get("state"), q.Get("code"), q.Get("iss"))
	if err != nil {
		s.logger.Warn("atproto oauth callback failed", "err", err)
		s.respondATProtoOAuth(w, r, "error", err.Error())
		return
	}
	if err := s.ensureATProtoLinkedIdentity(accountID, did, handle, "atproto-oauth"); err != nil {
		s.atprotoSessions.DeleteSession(accountID)
		s.respondATProtoOAuth(w, r, "error", err.Error())
		return
	}
	if acct, err := s.store.GetAccount(accountID); err == nil {
		s.audit(acct, "atproto.login", "method", "oauth", "")
	}
	s.hub.publish("refresh", map[string]any{"topic": "atproto", "account_id": accountID})
	s.respondATProtoOAuth(w, r, "connected", "")
}

func (s *Server) respondATProtoOAuth(w http.ResponseWriter, r *http.Request, status, message string) {
	q := url.Values{"atproto": {status}}
	if status != "connected" && message != "" {
		if len(message) > 300 {
			message = message[:300]
		}
		q.Set("message", message)
	}
	http.Redirect(w, r, "/?"+q.Encode(), http.StatusFound)
}

func (s *Server) atprotoOAuthBaseURL(r *http.Request) string {
	if base := strings.TrimRight(strings.TrimSpace(s.instanceURL), "/"); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// atprotoOAuthClientConfig returns the client_id URL and callback URL for the
// current instance. Public HTTPS instances use a hosted client metadata
// document; localhost development uses the AT Protocol virtual metadata
// exception (http://localhost with redirect_uri/scope query parameters).
func atprotoOAuthClientConfig(base string) (clientID, redirectURI string, err error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return "", "", fmt.Errorf("インスタンス URL が設定されていません")
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", fmt.Errorf("インスタンス URL が不正です")
	}
	redirectURI = base + "/api/v1/atproto/oauth/callback"
	if u.Scheme == "http" && strings.EqualFold(u.Hostname(), "localhost") {
		q := url.Values{}
		q.Set("redirect_uri", redirectURI)
		q.Set("scope", atprotoOAuthScope)
		return "http://localhost?" + q.Encode(), redirectURI, nil
	}
	if u.Scheme != "https" {
		return "", "", fmt.Errorf("AT Protocol OAuth は HTTPS の公開インスタンス URL で利用できます（ローカル開発ではアプリパスワードを使用してください）")
	}
	return base + "/api/v1/atproto/oauth/client-metadata.json", redirectURI, nil
}

func (s *Server) atprotoOAuthAvailable(r *http.Request) bool {
	if s.atprotoSessions == nil {
		return false
	}
	if _, ok := s.atprotoSessions.(ATProtoOAuthManager); !ok {
		return false
	}
	_, _, err := atprotoOAuthClientConfig(s.atprotoOAuthBaseURL(r))
	return err == nil
}

// ensureATProtoLinkedIdentity creates or verifies the AT Protocol linked
// identity after a successful PDS login (password or OAuth). The login itself
// proves account ownership, so no separate identity-link step is required.
func (s *Server) ensureATProtoLinkedIdentity(accountID, did, handle, proofMethod string) error {
	accountID = strings.TrimSpace(accountID)
	did = strings.TrimSpace(did)
	handle = strings.TrimSpace(handle)
	if accountID == "" || did == "" {
		return fmt.Errorf("%w: missing AT Protocol identity", interop.ErrInvalidInput)
	}
	identities := s.store.ListIdentities(accountID)
	var linked *model.LinkedIdentity
	for i := range identities {
		if identities[i].Protocol != model.ProtocolATProto {
			continue
		}
		identifier := strings.TrimPrefix(strings.TrimSpace(identities[i].Identifier), "@")
		display := strings.TrimPrefix(strings.TrimSpace(identities[i].DisplayHandle), "@")
		if strings.EqualFold(identifier, did) ||
			(handle != "" && (strings.EqualFold(identifier, handle) || strings.EqualFold(display, handle))) {
			linked = &identities[i]
			break
		}
	}
	now := s.clock().UTC()
	if linked != nil {
		if !linked.Verified {
			if _, err := s.store.VerifyIdentity(linked.ID, model.Proof{Method: proofMethod}, now); err != nil {
				return err
			}
			s.hub.publish("refresh", map[string]any{"topic": "identities"})
		}
		return nil
	}
	for i := range identities {
		if identities[i].Protocol == model.ProtocolATProto {
			return newAPIError(http.StatusConflict, "atproto_identity_mismatch", "この KNOTIA アカウントには別の AT Protocol Identity がリンクされています")
		}
	}
	identifier := handle
	if identifier == "" {
		identifier = did
	}
	li := &model.LinkedIdentity{
		ID:            model.NewID("identity"),
		AccountID:     accountID,
		Protocol:      model.ProtocolATProto,
		Identifier:    identifier,
		DisplayHandle: identifier,
		Proof:         model.Proof{Method: proofMethod},
		Verified:      true,
		CreatedAt:     now,
		VerifiedAt:    &now,
	}
	if parsed, err := s.resolver.Parse(identifier); err == nil {
		li.Instance = parsed.Instance
		if parsed.Handle != "" {
			li.DisplayHandle = parsed.Handle
		}
	}
	if err := s.store.AddIdentity(li); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return newAPIError(http.StatusConflict, "atproto_identity_already_linked", "この AT Protocol アカウントは別の KNOTIA アカウントにリンクされています")
		}
		return err
	}
	s.hub.publish("refresh", map[string]any{"topic": "identities"})
	return nil
}
