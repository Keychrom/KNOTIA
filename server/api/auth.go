package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const (
	sessionCookieName = "knotia_session"
	sessionTTL        = 30 * 24 * time.Hour
)

var errUnauthenticated = errors.New("api: authentication required")

// apiError is an error with an explicit HTTP status and machine-readable code.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.message }

func newAPIError(status int, code, message string) *apiError {
	return &apiError{status: status, code: code, message: message}
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
		MaxAge:   int(sessionTTL.Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
		MaxAge:   -1,
	})
}

// isSecureRequest reports whether the client reached us over HTTPS (directly
// or through a TLS-terminating proxy such as Cloudflare Tunnel).
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func sessionTokenFromRequest(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// authenticate resolves the current account from the session cookie, a bearer
// session token, or a bearer API token.
func (s *Server) authenticate(r *http.Request) (*model.Account, error) {
	token := sessionTokenFromRequest(r)
	if token == "" {
		return nil, errUnauthenticated
	}
	if sess, err := s.store.GetSession(token); err == nil {
		if acct, err := s.store.GetAccount(sess.AccountID); err == nil && !acct.Disabled {
			return acct, nil
		}
		return nil, errUnauthenticated
	}
	if meta, ok := s.store.FindAPIToken(token); ok {
		if acct, err := s.store.GetAccount(meta.AccountID); err == nil && !acct.Disabled {
			return acct, nil
		}
	}
	return nil, errUnauthenticated
}

// requireAccount writes a 401 response and returns false when the request is
// not authenticated.
func (s *Server) requireAccount(w http.ResponseWriter, r *http.Request) (*model.Account, bool) {
	acct, err := s.authenticate(r)
	if err != nil {
		s.writeError(w, err)
		return nil, false
	}
	return acct, true
}

// handleRegister creates a new account with a password, signs it in, and
// returns a session token. The first account on an instance becomes admin.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Bio         string `json:"bio"`
		AvatarURL   string `json:"avatar_url"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.registerLimiter.allow("register|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "3600")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many registration attempts; try again later"))
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernamePattern.MatchString(req.Username) {
		s.writeError(w, fmt.Errorf("%w: username must match %s", interop.ErrInvalidInput, usernamePattern.String()))
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		s.writeError(w, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err))
		return
	}
	display := strings.TrimSpace(req.DisplayName)
	if display == "" {
		display = req.Username
	}
	now := s.clock().UTC()
	role := model.RoleUser
	if len(s.store.ListAccounts()) == 0 {
		role = model.RoleAdmin
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.writeError(w, err)
		return
	}
	account := &model.Account{
		ID:          model.NewID("user"),
		Username:    req.Username,
		Handle:      "@" + strings.ToLower(req.Username) + "@" + s.domain,
		DisplayName: display,
		Bio:         req.Bio,
		AvatarURL:   req.AvatarURL,
		Role:        role,
		CreatedAt:   now,
	}
	if err := s.store.CreateAccount(account); err != nil {
		s.writeError(w, err)
		return
	}
	if err := s.store.SetPassword(account.ID, hash); err != nil {
		s.writeError(w, err)
		return
	}
	token, _ := s.store.CreateSession(account.ID, now, sessionTTL)
	s.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusCreated, map[string]any{
		"account": s.accountView(account),
		"token":   token,
	})
}

// handleLogin authenticates with username and password and starts a session.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	username := strings.TrimSpace(req.Username)
	if !s.loginLimiter.allow("login|"+clientIP(r)+"|"+strings.ToLower(username), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later"))
		return
	}
	badCredentials := newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
	account, err := s.store.GetAccountByUsername(username)
	if err != nil {
		// Perform no hash check for unknown users, but keep the same response.
		s.writeError(w, badCredentials)
		return
	}
	hash, err := s.store.GetPasswordHash(account.ID)
	if err != nil || !auth.VerifyPassword(req.Password, hash) {
		s.writeError(w, badCredentials)
		return
	}
	if account.Disabled {
		s.writeError(w, newAPIError(http.StatusForbidden, "account_disabled", "this account has been disabled"))
		return
	}
	now := s.clock().UTC()
	token, _ := s.store.CreateSession(account.ID, now, sessionTTL)
	s.setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"account": s.accountView(account),
		"token":   token,
	})
}

// handleLogout deletes the current session (cookie or bearer) and clears the
// session cookie.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if token := sessionTokenFromRequest(r); token != "" {
		s.store.DeleteSession(token)
	}
	s.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// handleMe returns the authenticated account.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.accountView(account))
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	tokens := s.store.ListAPITokens(account.ID)
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "count": len(tokens)})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if r.ContentLength != 0 {
		if err := s.decodeJSON(r, &req); err != nil {
			s.writeError(w, err)
			return
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "API token"
	}
	token, meta := s.store.CreateAPIToken(account.ID, name, s.clock().UTC())
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":      token,
		"token_info": meta,
		"note":       "store this token now; it will not be shown again",
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.RevokeAPIToken(account.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
