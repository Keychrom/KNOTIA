package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

const (
	linoaMaxResponseBytes = 4 << 20
	linoaUserAgent        = "KNOTIA (+https://github.com/Keychrom/KNOTIA)"
)

// linoaProvider implements the Linoa Protocol v0.2 client API (OAuth PKCE and
// community/channel/invite/message endpoints).
type linoaProvider struct {
	client *http.Client
}

func newLinoaProvider(client *http.Client) *linoaProvider {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &linoaProvider{client: client}
}

func (p *linoaProvider) Descriptor() Descriptor {
	return Descriptor{
		ID:          ProviderLinoa,
		Name:        "Linoa",
		Status:      "available",
		Description: "オープンソースの分散型コミュニティチャット。Linoa アカウントでログインし、コミュニティ・チャンネル・招待・メッセージを KNOTIA から管理できます。",
		AuthType:    "oauth2_pkce",
		Scopes:      []string{"profile", "read", "write"},
		Capabilities: []string{
			"communities.read", "communities.write", "discover.read",
			"channels.write", "invites.write", "members.read",
			"messages.read", "messages.write",
		},
		DocsURL: "https://linoa-pc.github.io/docs/apps",
		Notes:   "Linoa の「Developer apps」で public クライアントを登録し、リダイレクト URI を一致させてください。",
	}
}

func linoaError(status int, body []byte) *UpstreamError {
	trimmed := bytes.TrimSpace(body)
	var apiShape struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(trimmed, &apiShape) == nil && (apiShape.Error.Code != "" || apiShape.Error.Message != "") {
		return &UpstreamError{Status: status, Code: apiShape.Error.Code, Message: apiShape.Error.Message}
	}
	var oauthShape struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(trimmed, &oauthShape) == nil && oauthShape.Error != "" {
		msg := oauthShape.ErrorDescription
		if msg == "" {
			msg = oauthShape.Error
		}
		return &UpstreamError{Status: status, Code: oauthShape.Error, Message: msg}
	}
	msg := strings.TrimSpace(string(trimmed))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = fmt.Sprintf("Linoa がステータス %d を返しました", status)
	}
	return &UpstreamError{Status: status, Message: msg}
}

func (p *linoaProvider) getJSON(ctx context.Context, rawURL, accessToken string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", linoaUserAgent)
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("Linoa サーバーに接続できません: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, linoaMaxResponseBytes))
	if err != nil {
		return fmt.Errorf("Linoa の応答読み取りに失敗しました: %v", err)
	}
	if resp.StatusCode >= 400 {
		return linoaError(resp.StatusCode, body)
	}
	if out != nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("Linoa の応答を解析できません: %v", err)
		}
	}
	return nil
}

func (p *linoaProvider) Discover(ctx context.Context, serverURL string) (ServerInfo, error) {
	var doc struct {
		Server      string `json:"server"`
		DisplayName string `json:"display_name"`
		Protocol    struct {
			Name     string   `json:"name"`
			Features []string `json:"features"`
		} `json:"protocol"`
	}
	if err := p.getJSON(ctx, serverURL+"/.well-known/linoa", "", &doc); err != nil {
		return ServerInfo{}, err
	}
	features := append([]string(nil), doc.Protocol.Features...)
	supported := false
	for _, f := range features {
		if f == "oauth.pkce" {
			supported = true
			break
		}
	}
	if !supported {
		return ServerInfo{}, &UpstreamError{
			Status:  http.StatusBadRequest,
			Code:    "oauth_unsupported",
			Message: "この Linoa サーバーは外部アプリ連携（oauth.pkce）に対応していません",
		}
	}
	return ServerInfo{Server: doc.Server, DisplayName: doc.DisplayName, Features: features}, nil
}

func (p *linoaProvider) AuthorizeURL(serverURL, clientID, redirectURI, state, challenge, scope string) (string, error) {
	u, err := url.Parse(serverURL + "/oauth/authorize")
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", scope)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (p *linoaProvider) postForm(ctx context.Context, endpoint string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", linoaUserAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Linoa サーバーに接続できません: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, linoaMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("Linoa の応答読み取りに失敗しました: %v", err)
	}
	if resp.StatusCode >= 400 {
		return nil, linoaError(resp.StatusCode, body)
	}
	return body, nil
}

func (p *linoaProvider) ExchangeCode(ctx context.Context, serverURL, clientID, code, redirectURI, verifier string) (TokenSet, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	form.Set("code_verifier", verifier)
	body, err := p.postForm(ctx, serverURL+"/api/v1/oauth/token", form)
	if err != nil {
		return TokenSet{}, err
	}
	var ts TokenSet
	if err := json.Unmarshal(body, &ts); err != nil {
		return TokenSet{}, fmt.Errorf("Linoa のトークン応答を解析できません: %v", err)
	}
	return ts, nil
}

func (p *linoaProvider) Refresh(ctx context.Context, serverURL, clientID, refreshToken string) (TokenSet, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", clientID)
	body, err := p.postForm(ctx, serverURL+"/api/v1/oauth/token", form)
	if err != nil {
		return TokenSet{}, err
	}
	var ts TokenSet
	if err := json.Unmarshal(body, &ts); err != nil {
		return TokenSet{}, fmt.Errorf("Linoa のトークン応答を解析できません: %v", err)
	}
	return ts, nil
}

func (p *linoaProvider) Revoke(ctx context.Context, serverURL, clientID, token string) error {
	form := url.Values{}
	form.Set("token", token)
	if clientID != "" {
		form.Set("client_id", clientID)
	}
	_, err := p.postForm(ctx, serverURL+"/api/v1/oauth/revoke", form)
	return err
}

func (p *linoaProvider) FetchMe(ctx context.Context, serverURL, accessToken string) (ExternalIdentity, error) {
	var user struct {
		UserID      string          `json:"user_id"`
		Handle      string          `json:"handle"`
		DisplayName string          `json:"display_name"`
		Avatar      json.RawMessage `json:"avatar"`
	}
	if err := p.getJSON(ctx, serverURL+"/api/v1/users/@me", accessToken, &user); err != nil {
		return ExternalIdentity{}, err
	}
	avatarURL := ""
	if len(user.Avatar) > 0 && user.Avatar[0] == '"' {
		_ = json.Unmarshal(user.Avatar, &avatarURL)
	}
	return ExternalIdentity{
		UserID:      user.UserID,
		Handle:      user.Handle,
		DisplayName: user.DisplayName,
		AvatarURL:   avatarURL,
	}, nil
}

func linoaEndpoint(resource string) (string, error) {
	resource = strings.Trim(strings.TrimSpace(resource), "/")
	if resource == "" || strings.Contains(resource, "..") || strings.ContainsAny(resource, "?#\\") {
		return "", fmt.Errorf("%w: invalid integration resource", ErrInvalidRequest)
	}
	if resource == "me" {
		return "/api/v1/users/@me", nil
	}
	return "/api/v1/" + resource, nil
}

func (p *linoaProvider) Do(ctx context.Context, conn *model.ExternalIntegration, method, resource string, query url.Values, body []byte, idempotencyKey string) (json.RawMessage, error) {
	endpoint, err := linoaEndpoint(resource)
	if err != nil {
		return nil, err
	}
	u := strings.TrimRight(conn.ServerURL, "/") + endpoint
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), u, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", linoaUserAgent)
	req.Header.Set("Authorization", "Bearer "+conn.AccessToken)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if idempotencyKey != "" && isMutation(method) {
		req.Header.Set("Linoa-Idempotency-Key", idempotencyKey)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "server_unreachable", Message: fmt.Sprintf("Linoa サーバーに接続できません: %v", err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, linoaMaxResponseBytes))
	if err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "read_failed", Message: fmt.Sprintf("Linoa の応答読み取りに失敗しました: %v", err)}
	}
	if resp.StatusCode >= 400 {
		return nil, linoaError(resp.StatusCode, raw)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage(`{"ok":true}`), nil
	}
	if !json.Valid(raw) {
		wrapped, _ := json.Marshal(map[string]string{"raw": string(raw)})
		return json.RawMessage(wrapped), nil
	}
	return json.RawMessage(raw), nil
}

// unavailableProvider is a registered provider placeholder. It keeps provider
// metadata and the management UI extensible without enabling connections.
type unavailableProvider struct {
	desc Descriptor
}

func (p *unavailableProvider) Descriptor() Descriptor { return p.desc }

func (p *unavailableProvider) Discover(context.Context, string) (ServerInfo, error) {
	return ServerInfo{}, ErrNotAvailable
}

func (p *unavailableProvider) AuthorizeURL(string, string, string, string, string, string) (string, error) {
	return "", ErrNotAvailable
}

func (p *unavailableProvider) ExchangeCode(context.Context, string, string, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *unavailableProvider) Refresh(context.Context, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *unavailableProvider) Revoke(context.Context, string, string, string) error {
	return ErrNotAvailable
}

func (p *unavailableProvider) FetchMe(context.Context, string, string) (ExternalIdentity, error) {
	return ExternalIdentity{}, ErrNotAvailable
}

func (p *unavailableProvider) Do(context.Context, *model.ExternalIntegration, string, string, url.Values, []byte, string) (json.RawMessage, error) {
	return nil, ErrNotAvailable
}

var (
	_ Provider = (*linoaProvider)(nil)
	_ Provider = (*unavailableProvider)(nil)
)
