package api

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const maxTokenAllowedIPs = 20

// normalizeTokenAllowedIPs validates and canonicalizes a token IP allowlist.
// Bare IPs become single-host CIDRs; duplicate entries are removed.
func normalizeTokenAllowedIPs(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		v := strings.TrimSpace(item)
		if v == "" {
			continue
		}
		var normalized string
		if strings.Contains(v, "/") {
			_, network, err := net.ParseCIDR(v)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid allowed_ips entry %q", interop.ErrInvalidInput, v)
			}
			normalized = network.String()
		} else {
			ip := net.ParseIP(v)
			if ip == nil {
				return nil, fmt.Errorf("%w: invalid allowed_ips entry %q", interop.ErrInvalidInput, v)
			}
			if v4 := ip.To4(); v4 != nil {
				normalized = v4.String() + "/32"
			} else {
				normalized = ip.String() + "/128"
			}
		}
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		out = append(out, normalized)
	}
	if len(out) > maxTokenAllowedIPs {
		return nil, fmt.Errorf("%w: allowed_ips supports at most %d entries", interop.ErrInvalidInput, maxTokenAllowedIPs)
	}
	return out, nil
}

// tokenIPAllowed reports whether an API token with an allowlist may be used
// from the given client address. Tokens without allowed_ips are unrestricted.
func tokenIPAllowed(token *model.APIToken, rawIP string) bool {
	if len(token.AllowedIPs) == 0 {
		return true
	}
	raw := strings.TrimSpace(rawIP)
	ip := net.ParseIP(raw)
	if ip == nil {
		if host, _, err := net.SplitHostPort(raw); err == nil {
			ip = net.ParseIP(host)
		}
	}
	if ip == nil {
		return false
	}
	for _, entry := range token.AllowedIPs {
		entry = strings.TrimSpace(entry)
		if strings.Contains(entry, "/") {
			if _, network, err := net.ParseCIDR(entry); err == nil && network.Contains(ip) {
				return true
			}
			continue
		}
		if parsed := net.ParseIP(entry); parsed != nil && parsed.Equal(ip) {
			return true
		}
	}
	return false
}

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
	NewDevice  bool       `json:"new_device,omitempty"`
	Trusted    bool       `json:"trusted,omitempty"`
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
		NewDevice:  sess.NewDevice,
		Trusted:    sess.Trusted,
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
	s.emitWebhookEvent(model.WebhookEventSessionRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"handle":     account.Handle,
		"session_id": sessionID,
		"current":    sessionID == currentID,
		"by_admin":   false,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	currentID := s.currentSessionID(r)
	revoked := s.store.RevokeOtherSessions(account.ID, currentID)
	s.emitWebhookEvent(model.WebhookEventSessionRevoked, map[string]any{
		"account_id": account.ID,
		"username":   account.Username,
		"handle":     account.Handle,
		"revoked":    revoked,
		"by_admin":   false,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked": revoked,
		"count":   len(s.store.ListSessions(account.ID)),
	})
}

// handleSessionTrust marks the session's device as trusted (POST) or
// untrusted (DELETE). Trust applies to all active sessions with the same IP
// and User-Agent and is inherited by future logins from that device.
func (s *Server) handleSessionTrust(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.PathValue("id"))
	if sessionID == "" {
		s.writeError(w, newInvalidInput("session id is required"))
		return
	}
	trusted := r.Method == http.MethodPost
	sess, err := s.store.SetSessionTrusted(account.ID, sessionID, trusted)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionToView(*sess, s.currentSessionID(r)))
}

func (s *Server) registerSessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/sessions", s.handleListSessions)
	mux.HandleFunc("POST /api/v1/auth/sessions/revoke-others", s.handleRevokeOtherSessions)
	mux.HandleFunc("POST /api/v1/auth/sessions/{id}/trust", s.handleSessionTrust)
	mux.HandleFunc("DELETE /api/v1/auth/sessions/{id}/trust", s.handleSessionTrust)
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
	if !tokenIPAllowed(token, clientIP(r)) {
		return newAPIError(http.StatusForbidden, "token_ip_not_allowed",
			"this API token is not allowed from this IP address")
	}
	return nil
}
