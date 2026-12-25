package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const passkeyCeremonyTTL = 5 * time.Minute

type passkeyCeremony struct {
	kind      string // "register" | "login"
	accountID string
	session   *webauthn.SessionData
	expires   time.Time
}

type passkeyService struct {
	wa     *webauthn.WebAuthn
	store  *store.Memory
	clock  func() time.Time
	mu     sync.Mutex
	states map[string]passkeyCeremony
}

type passkeyUser struct {
	account     *model.Account
	credentials []webauthn.Credential
}

var _ webauthn.User = (*passkeyUser)(nil)

func (u *passkeyUser) WebAuthnID() []byte                         { return []byte(u.account.ID) }
func (u *passkeyUser) WebAuthnName() string                       { return u.account.Username }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.account.DisplayName }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

// EnablePasskeys configures WebAuthn for this server. rpID is the domain
// (without scheme), origins are the allowed browser origins.
func (s *Server) EnablePasskeys(rpID, rpName string, origins []string) error {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: rpName,
		RPOrigins:     origins,
	})
	if err != nil {
		return err
	}
	s.passkeys = &passkeyService{
		wa: wa, store: s.store, clock: s.clock,
		states: make(map[string]passkeyCeremony),
	}
	return nil
}

func (p *passkeyService) userFor(account *model.Account) *passkeyUser {
	rows := p.store.ListPasskeys(account.ID)
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		var cred webauthn.Credential
		if err := json.Unmarshal(row.Credential, &cred); err != nil {
			continue
		}
		creds = append(creds, cred)
	}
	return &passkeyUser{account: account, credentials: creds}
}

func (p *passkeyService) putState(kind, accountID string, session *webauthn.SessionData) string {
	state := model.RandomToken(24)
	now := p.clock()
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, v := range p.states {
		if now.After(v.expires) {
			delete(p.states, k)
		}
	}
	p.states[state] = passkeyCeremony{kind: kind, accountID: accountID, session: session, expires: now.Add(passkeyCeremonyTTL)}
	return state
}

func (p *passkeyService) takeState(id, kind string) (*passkeyCeremony, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.states[id]
	if !ok {
		return nil, false
	}
	if c.kind != kind || p.clock().After(c.expires) {
		delete(p.states, id)
		return nil, false
	}
	delete(p.states, id)
	return &c, true
}

type passkeyInfo struct {
	ID         string     `json:"id"`
	Name       string     `json:"name,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func (s *Server) handleListPasskeys(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rows := s.store.ListPasskeys(current.ID)
	out := make([]passkeyInfo, 0, len(rows))
	for _, row := range rows {
		out = append(out, passkeyInfo{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt, LastUsedAt: row.LastUsedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": out, "count": len(out), "enabled": s.passkeys != nil})
}

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.passkeys == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	user := s.passkeys.userFor(current)
	creation, session, err := s.passkeys.wa.BeginRegistration(user)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "passkey_registration_failed", err.Error()))
		return
	}
	state := s.passkeys.putState("register", current.ID, session)
	writeJSON(w, http.StatusOK, map[string]any{"state": state, "options": creation})
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.passkeys == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	var req struct {
		State      string          `json:"state"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if strings.TrimSpace(req.State) == "" || len(req.Credential) == 0 {
		s.writeError(w, fmt.Errorf("%w: state and credential are required", interop.ErrInvalidInput))
		return
	}
	ceremony, ok := s.passkeys.takeState(req.State, "register")
	if !ok || ceremony.accountID != current.ID {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_passkey_state", "passkey state is invalid or expired"))
		return
	}
	account, err := s.store.GetAccount(current.ID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	user := s.passkeys.userFor(account)
	credReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "/api/v1/auth/passkeys/register/finish", bytes.NewReader(req.Credential))
	if err != nil {
		s.writeError(w, err)
		return
	}
	credReq.Header.Set("Content-Type", "application/json")
	cred, err := s.passkeys.wa.FinishRegistration(user, *ceremony.session, credReq)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "passkey_registration_failed", err.Error()))
		return
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		s.writeError(w, err)
		return
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Passkey"
	}
	now := s.clock().UTC()
	row := &model.Passkey{ID: id, AccountID: account.ID, Name: name, Credential: raw, CreatedAt: now}
	if err := s.store.AddPasskey(row); err != nil {
		if errors.Is(err, store.ErrConflict) {
			_ = s.store.UpdatePasskeyCredential(account.ID, id, raw, now)
		} else {
			s.writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, passkeyInfo{ID: id, Name: name, CreatedAt: now})
}

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	if s.passkeys == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	if !s.loginLimiter.allow("passkey-login|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later"))
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	account, err := s.store.GetAccountByUsername(strings.TrimSpace(req.Username))
	if err != nil || account.Disabled {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid username or no passkeys registered"))
		return
	}
	user := s.passkeys.userFor(account)
	if len(user.credentials) == 0 {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "invalid username or no passkeys registered"))
		return
	}
	assertion, session, err := s.passkeys.wa.BeginLogin(user)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "passkey_login_failed", err.Error()))
		return
	}
	state := s.passkeys.putState("login", account.ID, session)
	writeJSON(w, http.StatusOK, map[string]any{"state": state, "options": assertion})
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	if s.passkeys == nil {
		s.writeError(w, adapter.ErrNotImplemented)
		return
	}
	if !s.loginLimiter.allow("passkey-login|"+clientIP(r), s.clock()) {
		w.Header().Set("Retry-After", "300")
		s.writeError(w, newAPIError(http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later"))
		return
	}
	var req struct {
		State        string          `json:"state"`
		Credential   json.RawMessage `json:"credential"`
		CaptchaToken string          `json:"captcha_token"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if !s.enforceCaptcha(w, r, req.CaptchaToken, "login") {
		return
	}
	if strings.TrimSpace(req.State) == "" || len(req.Credential) == 0 {
		s.writeError(w, fmt.Errorf("%w: state and credential are required", interop.ErrInvalidInput))
		return
	}
	ceremony, ok := s.passkeys.takeState(req.State, "login")
	if !ok {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_passkey_state", "passkey state is invalid or expired"))
		return
	}
	account, err := s.activeAccount(ceremony.accountID)
	if err != nil || account.Disabled {
		s.writeError(w, newAPIError(http.StatusUnauthorized, "invalid_credentials", "account is unavailable"))
		return
	}
	user := s.passkeys.userFor(account)
	credReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "/api/v1/auth/passkeys/login/finish", bytes.NewReader(req.Credential))
	if err != nil {
		s.writeError(w, err)
		return
	}
	credReq.Header.Set("Content-Type", "application/json")
	cred, err := s.passkeys.wa.FinishLogin(user, *ceremony.session, credReq)
	if err != nil {
		s.recordLoginFailure(r, account.Username, "passkey_verification_failed", s.clock().UTC())
		s.writeError(w, newAPIError(http.StatusUnauthorized, "passkey_verification_failed", err.Error()))
		return
	}
	now := s.clock().UTC()
	if raw, err := json.Marshal(cred); err == nil {
		id := base64.RawURLEncoding.EncodeToString(cred.ID)
		_ = s.store.UpdatePasskeyCredential(account.ID, id, raw, now)
	}
	s.clearLoginFailures(r)
	s.recordLoginAttempt(r, account.Username, true, "passkey", now)
	s.store.RecordLogin(account.ID, now)
	meta := s.loginSessionMeta(r, account.ID, now, true)
	token, sess := s.store.CreateSessionWithMeta(account.ID, now, sessionTTL, meta)
	s.setSessionCookie(w, r, token)
	s.emitLoginAlert(account, r, "パスキー", meta.NewDevice)
	s.emitSessionCreatedWebhook(account, "passkey", sess)
	writeJSON(w, http.StatusOK, map[string]any{
		"account": s.accountViewWithAuthState(account),
		"token":   token,
	})
}

func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if err := s.store.DeletePasskey(current.ID, r.PathValue("id")); err != nil {
		s.writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
