package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func (s *Server) sessionMetaForRequest(r *http.Request) model.SessionMeta {
	return model.SessionMeta{
		UserAgent: r.UserAgent(),
		IP:        clientIP(r),
	}
}

func (s *Server) currentSessionID(r *http.Request) string {
	token := sessionTokenFromRequest(r)
	if token == "" {
		return ""
	}
	sess, err := s.store.GetSession(token)
	if err != nil {
		return ""
	}
	return sess.ID
}

type sessionView struct {
	ID         string     `json:"id"`
	Current    bool       `json:"current"`
	UserAgent  string     `json:"user_agent,omitempty"`
	IP         string     `json:"ip,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func sessionToView(sess model.Session, currentID string) sessionView {
	return sessionView{
		ID:         sess.ID,
		Current:    sess.ID != "" && sess.ID == currentID,
		UserAgent:  sess.UserAgent,
		IP:         sess.IP,
		CreatedAt:  sess.CreatedAt,
		ExpiresAt:  sess.ExpiresAt,
		LastUsedAt: sess.LastUsedAt,
	}
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	currentID := s.currentSessionID(r)
	sessions := s.store.ListSessions(account.ID)
	views := make([]sessionView, 0, len(sessions))
	for _, sess := range sessions {
		views = append(views, sessionToView(sess, currentID))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": views,
		"count":    len(views),
	})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		s.writeError(w, newInvalidInput("session id is required"))
		return
	}
	currentID := s.currentSessionID(r)
	if err := s.store.RevokeSessionByID(account.ID, sessionID); err != nil {
		s.writeError(w, err)
		return
	}
	if sessionID == currentID {
		s.clearSessionCookie(w, r)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	currentID := s.currentSessionID(r)
	revoked := s.store.RevokeOtherSessions(account.ID, currentID)
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked": revoked,
		"count":   len(s.store.ListSessions(account.ID)),
	})
}

func (s *Server) registerSessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/v1/auth/sessions/revoke-others", s.handleRevokeOtherSessions)
	mux.HandleFunc("DELETE /api/v1/auth/sessions/{id}", s.handleRevokeSession)
}

// isTokenManagementPath reports whether path exposes credential or session
// management that must not be reachable with an API token (preventing scope
// escalation by creating a broader token).
func isAdminRoleName(role string) bool {
	switch role {
	case model.RoleAdmin, model.RoleModerator, model.RoleOperator:
		return true
	}
	return false
}

func isTokenManagementPath(path string) bool {
	prefixes := []string{
		"/api/v1/auth/tokens",
		"/api/v1/auth/passkeys",
		"/api/v1/auth/2fa",
		"/api/v1/auth/sessions",
	}
	for _, prefix := range prefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func tokenHasScope(token *model.APIToken, scope string) bool {
	for _, existing := range token.Scopes {
		if existing == scope {
			return true
		}
	}
	return false
}

func tokenAllowsRequest(token *model.APIToken, r *http.Request) bool {
	if len(token.Scopes) == 0 {
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
		return tokenHasScope(token, model.APITokenScopeAdmin)
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return tokenHasScope(token, model.APITokenScopeRead) ||
			tokenHasScope(token, model.APITokenScopeWrite) ||
			tokenHasScope(token, model.APITokenScopeAdmin)
	default:
		return tokenHasScope(token, model.APITokenScopeWrite) ||
			tokenHasScope(token, model.APITokenScopeAdmin)
	}
}

func (s *Server) enforceAPITokenAccess(token *model.APIToken, r *http.Request) error {
	if isTokenManagementPath(r.URL.Path) {
		return newAPIError(http.StatusForbidden, "session_required",
			"this endpoint requires a browser session, not an API token")
	}
	if !tokenAllowsRequest(token, r) {
		return newAPIError(http.StatusForbidden, "insufficient_token_scope",
			"this API token does not have permission for this request")
	}
	return nil
}
