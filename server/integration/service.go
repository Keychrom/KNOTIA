// Package integration manages user-scoped connections to external chat
// services. Linoa uses OAuth 2.0 Authorization Code + PKCE; Fluxer uses bot or
// user session tokens; Zulip uses email + API key Basic authentication. New
// providers can be registered without changing the API or storage layers.
package integration

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	ProviderLinoa  = model.IntegrationProviderLinoa
	ProviderFluxer = model.IntegrationProviderFluxer
	ProviderZulip  = model.IntegrationProviderZulip

	pendingTTL     = 10 * time.Minute
	maxPending     = 2048
	refreshSkew    = 60 * time.Second
	callbackPath   = "/api/v1/integrations/linoa/callback"
	defaultTimeout = 25 * time.Second
)

var (
	ErrNotAvailable      = errors.New("integration: provider is not available")
	ErrNoConnection      = errors.New("integration: provider is not connected")
	ErrReconnectRequired = errors.New("integration: reconnect required")
	ErrInvalidServer     = errors.New("integration: invalid server URL")
	ErrInvalidRequest    = errors.New("integration: invalid request")
)

// Descriptor describes a chat provider for the connect/manage UI.
type Descriptor struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Status              string   `json:"status"` // available | planned
	Description         string   `json:"description"`
	AuthType            string   `json:"auth_type,omitempty"`
	Scopes              []string `json:"scopes,omitempty"`
	Capabilities        []string `json:"capabilities,omitempty"`
	PlannedCapabilities []string `json:"planned_capabilities,omitempty"`
	DocsURL             string   `json:"docs_url,omitempty"`
	Notes               string   `json:"notes,omitempty"`
}

// TokenSet is the normalized OAuth token response.
type TokenSet struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
	AppID        string `json:"app_id,omitempty"`
}

// ExternalIdentity is the connected user's profile on the external service.
type ExternalIdentity struct {
	UserID      string
	Handle      string
	DisplayName string
	AvatarURL   string
}

// ServerInfo is the subset of a remote service descriptor KNOTIA needs.
type ServerInfo struct {
	Server      string
	DisplayName string
	Features    []string
}

// Provider is implemented by each external chat service integration.
type Provider interface {
	Descriptor() Descriptor
	Discover(ctx context.Context, serverURL string) (ServerInfo, error)
	AuthorizeURL(serverURL, clientID, redirectURI, state, challenge, scope string) (string, error)
	ExchangeCode(ctx context.Context, serverURL, clientID, code, redirectURI, verifier string) (TokenSet, error)
	Refresh(ctx context.Context, serverURL, clientID, refreshToken string) (TokenSet, error)
	Revoke(ctx context.Context, serverURL, clientID, token string) error
	FetchMe(ctx context.Context, serverURL, accessToken string) (ExternalIdentity, error)
	// Do performs a normalized resource request (for example "communities",
	// "communities/{id}/channels", "channels/{id}/messages"). Providers map
	// normalized resources onto their own HTTP API.
	Do(ctx context.Context, conn *model.ExternalIntegration, method, resource string, query url.Values, body []byte, idempotencyKey string) (json.RawMessage, error)
}

// CredentialConnectInput connects a provider that authenticates with a token
// or API key instead of OAuth (Fluxer bot/user token, Zulip email + API key).
type CredentialConnectInput struct {
	AccountID string
	Provider  string
	ServerURL string
	Username  string
	Secret    string
	TokenKind string
}

// CredentialConnectResult is the normalized result of a credential login.
type CredentialConnectResult struct {
	ServerURL           string
	APIBase             string
	AuthMode            string
	TokenKind           string
	CredentialUser      string
	ExternalUserID      string
	ExternalHandle      string
	ExternalDisplayName string
	ExternalAvatarURL   string
	Scope               string
	AccessToken         string
	RefreshToken        string
	TokenExpiresAt      *time.Time
}

// CredentialProvider is implemented by providers that connect with a token or
// API key instead of OAuth.
type CredentialProvider interface {
	ConnectWithCredentials(ctx context.Context, in CredentialConnectInput) (*CredentialConnectResult, error)
}

// UpstreamError carries an HTTP status and machine-readable code returned by
// an external service.
type UpstreamError struct {
	Status  int
	Code    string
	Message string
}

func (e *UpstreamError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("external service returned status %d", e.Status)
}

// ConnectionView is the public (token-free) representation of a connection.
type ConnectionView struct {
	ID                  string     `json:"id"`
	Provider            string     `json:"provider"`
	ServerURL           string     `json:"server_url"`
	APIBase             string     `json:"api_base,omitempty"`
	ClientID            string     `json:"client_id"`
	AuthMode            string     `json:"auth_mode,omitempty"`
	TokenKind           string     `json:"token_kind,omitempty"`
	ExternalUserID      string     `json:"external_user_id,omitempty"`
	ExternalHandle      string     `json:"external_handle,omitempty"`
	ExternalDisplayName string     `json:"external_display_name,omitempty"`
	ExternalAvatarURL   string     `json:"external_avatar_url,omitempty"`
	Scope               string     `json:"scope,omitempty"`
	Connected           bool       `json:"connected"`
	NeedsReconnect      bool       `json:"needs_reconnect"`
	LastError           string     `json:"last_error,omitempty"`
	TokenExpiresAt      *time.Time `json:"token_expires_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// PendingOAuth is an in-flight authorization started by a KNOTIA account.
type PendingOAuth struct {
	State        string
	AccountID    string
	Provider     string
	ServerURL    string
	ClientID     string
	RedirectURI  string
	CodeVerifier string
	Scope        string
	FrontendBase string
	Popup        bool
	ExpiresAt    time.Time
}

// OAuthStartInput starts an authorization flow for an account.
type OAuthStartInput struct {
	AccountID    string
	Provider     string
	ServerURL    string
	ClientID     string
	RedirectURI  string
	FrontendBase string
	Popup        bool
	Scope        string
}

// OAuthStart is returned to the browser so it can open the provider consent
// screen.
type OAuthStart struct {
	Provider     string `json:"provider"`
	AuthorizeURL string `json:"authorize_url"`
	RedirectURI  string `json:"redirect_uri"`
	ServerURL    string `json:"server_url"`
	ClientID     string `json:"client_id"`
	Scope        string `json:"scope"`
	ServerName   string `json:"server_name,omitempty"`
}

// Service owns provider registration, OAuth flows and token refresh.
type Service struct {
	store      *store.Memory
	clock      func() time.Time
	logger     *slog.Logger
	httpClient *http.Client
	providers  map[string]Provider
	order      []string

	mu      sync.Mutex
	pending map[string]*PendingOAuth

	refreshMu sync.Mutex
}

// NewService creates the integration service with all registered providers.
func NewService(st *store.Memory, logger *slog.Logger, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	svc := &Service{
		store:      st,
		clock:      clock,
		logger:     logger,
		httpClient: &http.Client{Timeout: defaultTimeout},
		providers:  make(map[string]Provider),
		pending:    make(map[string]*PendingOAuth),
	}
	svc.Register(newLinoaProvider(svc.httpClient))
	svc.Register(newFluxerProvider(svc.httpClient))
	svc.Register(newZulipProvider(svc.httpClient))
	return svc
}

// Register adds a provider implementation to the registry.
func (s *Service) Register(p Provider) {
	if p == nil {
		return
	}
	desc := p.Descriptor()
	if desc.ID == "" {
		return
	}
	if _, exists := s.providers[desc.ID]; !exists {
		s.order = append(s.order, desc.ID)
	}
	s.providers[desc.ID] = p
}

// Providers returns descriptors in registration order.
func (s *Service) Providers() []Descriptor {
	out := make([]Descriptor, 0, len(s.order))
	for _, id := range s.order {
		if p := s.providers[id]; p != nil {
			out = append(out, p.Descriptor())
		}
	}
	return out
}

// Provider returns one provider descriptor.
func (s *Service) Provider(id string) (Descriptor, bool) {
	p, ok := s.providers[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return Descriptor{}, false
	}
	return p.Descriptor(), true
}

// CallbackPath is the KNOTIA API path Linoa redirects back to.
func CallbackPath() string { return callbackPath }

// NormalizeServerURL validates and normalizes an external server base URL.
func NormalizeServerURL(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", fmt.Errorf("%w: サーバー URL を入力してください", ErrInvalidServer)
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%w: http(s):// で始まる URL を入力してください", ErrInvalidServer)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if scheme != "https" && !(scheme == "http" && loopback) {
		return "", fmt.Errorf("%w: https URL を指定してください（ローカル開発は http://127.0.0.1 等のみ許可）", ErrInvalidServer)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: 認証情報・クエリ・フラグメントを含まないベース URL を指定してください", ErrInvalidServer)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

func randomVerifier() (string, error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// BeginOAuth validates the provider/server and creates a PKCE authorization
// URL. The returned state is kept server-side until the callback.
func (s *Service) BeginOAuth(ctx context.Context, in OAuthStartInput) (*OAuthStart, error) {
	providerID := strings.ToLower(strings.TrimSpace(in.Provider))
	provider, ok := s.providers[providerID]
	if !ok || provider.Descriptor().Status != "available" {
		return nil, ErrNotAvailable
	}
	if provider.Descriptor().AuthType != "oauth2_pkce" {
		return nil, fmt.Errorf("%w: このプロバイダーは OAuth ではなく認証情報（トークン / API キー）で接続します", ErrInvalidRequest)
	}
	serverURL, err := NormalizeServerURL(in.ServerURL)
	if err != nil {
		return nil, err
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID == "" {
		return nil, fmt.Errorf("%w: クライアント ID を入力してください", ErrInvalidRequest)
	}
	if len(clientID) > 256 || strings.ContainsAny(clientID, " \t\r\n") {
		return nil, fmt.Errorf("%w: クライアント ID の形式が不正です", ErrInvalidRequest)
	}
	redirectURI := strings.TrimSpace(in.RedirectURI)
	ru, err := url.Parse(redirectURI)
	if err != nil || ru.Scheme == "" || ru.Host == "" {
		return nil, fmt.Errorf("%w: リダイレクト URI が不正です", ErrInvalidRequest)
	}
	info, err := provider.Discover(ctx, serverURL)
	if err != nil {
		return nil, err
	}
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		scope = strings.Join(provider.Descriptor().Scopes, " ")
	}
	verifier, err := randomVerifier()
	if err != nil {
		return nil, fmt.Errorf("generate PKCE verifier: %w", err)
	}
	state := model.RandomToken(24)
	authorizeURL, err := provider.AuthorizeURL(serverURL, clientID, redirectURI, state, pkceChallenge(verifier), scope)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC()
	flow := &PendingOAuth{
		State:        state,
		AccountID:    in.AccountID,
		Provider:     providerID,
		ServerURL:    serverURL,
		ClientID:     clientID,
		RedirectURI:  redirectURI,
		CodeVerifier: verifier,
		Scope:        scope,
		FrontendBase: strings.TrimRight(strings.TrimSpace(in.FrontendBase), "/"),
		Popup:        in.Popup,
		ExpiresAt:    now.Add(pendingTTL),
	}
	s.mu.Lock()
	for key, existing := range s.pending {
		if !existing.ExpiresAt.After(now) {
			delete(s.pending, key)
		}
	}
	if len(s.pending) >= maxPending {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: too many pending authorizations", ErrInvalidRequest)
	}
	s.pending[state] = flow
	s.mu.Unlock()
	return &OAuthStart{
		Provider:     providerID,
		AuthorizeURL: authorizeURL,
		RedirectURI:  redirectURI,
		ServerURL:    serverURL,
		ClientID:     clientID,
		Scope:        scope,
		ServerName:   info.DisplayName,
	}, nil
}

// TakePending consumes and returns the pending OAuth flow for state.
func (s *Service) TakePending(state string) *PendingOAuth {
	state = strings.TrimSpace(state)
	if state == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	flow, ok := s.pending[state]
	if !ok {
		return nil
	}
	delete(s.pending, state)
	if !flow.ExpiresAt.After(s.clock().UTC()) {
		return nil
	}
	return flow
}

// FinishOAuth exchanges the authorization code, fetches the remote profile and
// stores (or refreshes) the account's connection.
func (s *Service) FinishOAuth(ctx context.Context, flow *PendingOAuth, code string) (*model.ExternalIntegration, error) {
	if flow == nil {
		return nil, fmt.Errorf("%w: OAuth state is invalid or expired", ErrInvalidRequest)
	}
	provider, ok := s.providers[flow.Provider]
	if !ok || provider.Descriptor().Status != "available" {
		return nil, ErrNotAvailable
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("%w: authorization code is missing", ErrInvalidRequest)
	}
	tokens, err := provider.ExchangeCode(ctx, flow.ServerURL, flow.ClientID, code, flow.RedirectURI, flow.CodeVerifier)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(tokens.AccessToken) == "" {
		return nil, fmt.Errorf("%w: token response did not include an access token", ErrInvalidRequest)
	}
	ident, err := provider.FetchMe(ctx, flow.ServerURL, tokens.AccessToken)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC()
	conn, err := s.store.GetExternalIntegration(flow.AccountID, flow.Provider)
	if errors.Is(err, store.ErrNotFound) {
		conn = &model.ExternalIntegration{
			ID:        model.NewID("integration"),
			AccountID: flow.AccountID,
			Provider:  flow.Provider,
			CreatedAt: now,
		}
	} else if err != nil {
		return nil, err
	}
	conn.ServerURL = flow.ServerURL
	conn.ClientID = flow.ClientID
	conn.AuthMode = "oauth_pkce"
	conn.APIBase = ""
	conn.TokenKind = ""
	conn.CredentialUser = ""
	conn.Scope = tokens.Scope
	if conn.Scope == "" {
		conn.Scope = flow.Scope
	}
	conn.ExternalUserID = ident.UserID
	conn.ExternalHandle = ident.Handle
	conn.ExternalDisplayName = ident.DisplayName
	conn.ExternalAvatarURL = ident.AvatarURL
	conn.AccessToken = tokens.AccessToken
	if tokens.RefreshToken != "" {
		conn.RefreshToken = tokens.RefreshToken
	}
	if tokens.ExpiresIn > 0 {
		expires := now.Add(time.Duration(tokens.ExpiresIn) * time.Second)
		conn.TokenExpiresAt = &expires
	} else {
		conn.TokenExpiresAt = nil
	}
	conn.LastError = ""
	conn.UpdatedAt = now
	if err := s.store.SaveExternalIntegration(conn); err != nil {
		return nil, err
	}
	return conn, nil
}

// ConnectWithCredentials validates a token/API-key connection, stores it and
// returns the token-free connection view.
func (s *Service) ConnectWithCredentials(ctx context.Context, in CredentialConnectInput) (*ConnectionView, error) {
	providerID := strings.ToLower(strings.TrimSpace(in.Provider))
	provider, ok := s.providers[providerID]
	if !ok || provider.Descriptor().Status != "available" {
		return nil, ErrNotAvailable
	}
	if provider.Descriptor().AuthType == "oauth2_pkce" {
		return nil, fmt.Errorf("%w: このプロバイダーは OAuth で接続してください", ErrInvalidRequest)
	}
	connector, ok := provider.(CredentialProvider)
	if !ok {
		return nil, ErrNotAvailable
	}
	in.Provider = providerID
	result, err := connector.ConnectWithCredentials(ctx, in)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.AccessToken) == "" {
		return nil, fmt.Errorf("%w: 認証情報が空です", ErrInvalidRequest)
	}
	now := s.clock().UTC()
	conn, err := s.store.GetExternalIntegration(in.AccountID, providerID)
	if errors.Is(err, store.ErrNotFound) {
		conn = &model.ExternalIntegration{
			ID:        model.NewID("integration"),
			AccountID: in.AccountID,
			Provider:  providerID,
			CreatedAt: now,
		}
	} else if err != nil {
		return nil, err
	}
	conn.ServerURL = result.ServerURL
	conn.APIBase = result.APIBase
	conn.ClientID = ""
	conn.AuthMode = result.AuthMode
	if conn.AuthMode == "" {
		conn.AuthMode = provider.Descriptor().AuthType
	}
	conn.TokenKind = result.TokenKind
	conn.CredentialUser = result.CredentialUser
	conn.Scope = result.Scope
	conn.ExternalUserID = result.ExternalUserID
	conn.ExternalHandle = result.ExternalHandle
	conn.ExternalDisplayName = result.ExternalDisplayName
	conn.ExternalAvatarURL = result.ExternalAvatarURL
	conn.AccessToken = result.AccessToken
	conn.RefreshToken = result.RefreshToken
	conn.TokenExpiresAt = result.TokenExpiresAt
	conn.LastError = ""
	conn.UpdatedAt = now
	if err := s.store.SaveExternalIntegration(conn); err != nil {
		return nil, err
	}
	view := connectionView(conn)
	return &view, nil
}

func connectionView(conn *model.ExternalIntegration) ConnectionView {
	needsReconnect := conn.LastError != "" ||
		(conn.AccessToken == "" && conn.RefreshToken == "") ||
		(conn.RefreshToken == "" && conn.TokenExpiresAt != nil && !conn.TokenExpiresAt.After(time.Now().UTC()))
	return ConnectionView{
		ID:                  conn.ID,
		Provider:            conn.Provider,
		ServerURL:           conn.ServerURL,
		APIBase:             conn.APIBase,
		ClientID:            conn.ClientID,
		AuthMode:            conn.AuthMode,
		TokenKind:           conn.TokenKind,
		ExternalUserID:      conn.ExternalUserID,
		ExternalHandle:      conn.ExternalHandle,
		ExternalDisplayName: conn.ExternalDisplayName,
		ExternalAvatarURL:   conn.ExternalAvatarURL,
		Scope:               conn.Scope,
		Connected:           true,
		NeedsReconnect:      needsReconnect,
		LastError:           conn.LastError,
		TokenExpiresAt:      conn.TokenExpiresAt,
		CreatedAt:           conn.CreatedAt,
		UpdatedAt:           conn.UpdatedAt,
	}
}

// ListConnections returns token-free connection views for accountID.
func (s *Service) ListConnections(accountID string) []ConnectionView {
	conns := s.store.ListExternalIntegrations(accountID)
	out := make([]ConnectionView, 0, len(conns))
	for i := range conns {
		out = append(out, connectionView(&conns[i]))
	}
	return out
}

// GetConnection returns an account's connection view for one provider.
func (s *Service) GetConnection(accountID, provider string) (*ConnectionView, error) {
	conn, err := s.store.GetExternalIntegration(accountID, provider)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNoConnection
		}
		return nil, err
	}
	view := connectionView(conn)
	return &view, nil
}

// Disconnect revokes the remote tokens (best-effort) and removes the local
// connection.
func (s *Service) Disconnect(ctx context.Context, accountID, provider string) error {
	providerID := strings.ToLower(strings.TrimSpace(provider))
	conn, err := s.store.GetExternalIntegration(accountID, providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if p, ok := s.providers[providerID]; ok && p.Descriptor().AuthType == "oauth2_pkce" {
		token := conn.RefreshToken
		if token == "" {
			token = conn.AccessToken
		}
		if token != "" {
			if revokeErr := p.Revoke(ctx, conn.ServerURL, conn.ClientID, token); revokeErr != nil {
				s.logger.Debug("integration: token revoke failed", "provider", providerID, "err", revokeErr)
			}
		}
	}
	return s.store.DeleteExternalIntegration(conn.ID)
}

func tokenExpired(conn *model.ExternalIntegration, now time.Time) bool {
	if strings.TrimSpace(conn.AccessToken) == "" {
		return true
	}
	if conn.TokenExpiresAt == nil {
		return false
	}
	return !conn.TokenExpiresAt.After(now.Add(refreshSkew))
}

// refreshConnection rotates tokens. Linoa refresh tokens are single-use, so
// refreshes are serialized and the stored connection is re-read inside the
// lock before contacting the provider.
func (s *Service) refreshConnection(ctx context.Context, conn *model.ExternalIntegration, force bool) (*model.ExternalIntegration, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	latest, err := s.store.GetExternalIntegrationByID(conn.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNoConnection
		}
		return nil, err
	}
	now := s.clock().UTC()
	if !force && !tokenExpired(latest, now) {
		return latest, nil
	}
	provider, ok := s.providers[latest.Provider]
	if !ok || provider.Descriptor().Status != "available" {
		return nil, ErrNotAvailable
	}
	if strings.TrimSpace(latest.RefreshToken) == "" || provider.Descriptor().AuthType != "oauth2_pkce" {
		latest.LastError = "再認証が必要です"
		latest.UpdatedAt = now
		_ = s.store.SaveExternalIntegration(latest)
		return nil, ErrReconnectRequired
	}
	tokens, err := provider.Refresh(ctx, latest.ServerURL, latest.ClientID, latest.RefreshToken)
	if err != nil {
		s.logger.Warn("integration: token refresh failed", "provider", latest.Provider, "err", err)
		latest.LastError = "認証の有効期限が切れました。再接続してください。"
		latest.UpdatedAt = now
		_ = s.store.SaveExternalIntegration(latest)
		return nil, ErrReconnectRequired
	}
	if strings.TrimSpace(tokens.AccessToken) == "" {
		return nil, fmt.Errorf("%w: token refresh response did not include an access token", ErrReconnectRequired)
	}
	latest.AccessToken = tokens.AccessToken
	if tokens.RefreshToken != "" {
		latest.RefreshToken = tokens.RefreshToken
	}
	if tokens.Scope != "" {
		latest.Scope = tokens.Scope
	}
	if tokens.ExpiresIn > 0 {
		expires := now.Add(time.Duration(tokens.ExpiresIn) * time.Second)
		latest.TokenExpiresAt = &expires
	}
	latest.LastError = ""
	latest.UpdatedAt = now
	if err := s.store.SaveExternalIntegration(latest); err != nil {
		return nil, err
	}
	return latest, nil
}

func upstreamUnauthorized(err error) bool {
	var up *UpstreamError
	if errors.As(err, &up) {
		return up.Status == http.StatusUnauthorized || up.Code == "invalid_token" || up.Code == "unauthorized"
	}
	return false
}

func idempotencyKey() string {
	return model.RandomToken(16)
}

func isMutation(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// Do performs an authenticated request against the account's connected
// provider, refreshing tokens transparently when needed.
func (s *Service) Do(ctx context.Context, accountID, providerID, method, resource string, query url.Values, body []byte) (json.RawMessage, error) {
	providerID = strings.ToLower(strings.TrimSpace(providerID))
	provider, ok := s.providers[providerID]
	if !ok || provider.Descriptor().Status != "available" {
		return nil, ErrNotAvailable
	}
	conn, err := s.store.GetExternalIntegration(accountID, providerID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrNoConnection
		}
		return nil, err
	}
	conn, err = s.refreshIfNeeded(ctx, conn)
	if err != nil {
		return nil, err
	}
	key := ""
	if isMutation(method) {
		key = idempotencyKey()
	}
	raw, err := provider.Do(ctx, conn, method, resource, query, body, key)
	if err != nil && upstreamUnauthorized(err) {
		refreshed, refreshErr := s.refreshConnection(ctx, conn, true)
		if refreshErr != nil {
			return nil, refreshErr
		}
		raw, err = provider.Do(ctx, refreshed, method, resource, query, body, key)
	}
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *Service) refreshIfNeeded(ctx context.Context, conn *model.ExternalIntegration) (*model.ExternalIntegration, error) {
	if strings.TrimSpace(conn.LastError) != "" {
		return nil, ErrReconnectRequired
	}
	if !tokenExpired(conn, s.clock().UTC()) {
		return conn, nil
	}
	return s.refreshConnection(ctx, conn, false)
}

func parseIntegrationTimestamp(raw string) (time.Time, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, v)
}

func nowUTC() time.Time { return time.Now().UTC() }
