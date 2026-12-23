package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

const fluxerUserAgent = "KNOTIA (+https://github.com/Keychrom/KNOTIA)"

// fluxerProvider integrates Fluxer (Discord-compatible chat) through bot tokens
// or user session tokens. Fluxer OAuth2 scopes currently cover identify/guilds
// reads only, so channel/message operations use token authentication.
type fluxerProvider struct {
	client *http.Client
}

func newFluxerProvider(client *http.Client) *fluxerProvider {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &fluxerProvider{client: client}
}

func (p *fluxerProvider) Descriptor() Descriptor {
	return Descriptor{
		ID:       ProviderFluxer,
		Name:     "Fluxer",
		Status:   "available",
		AuthType: "token",
		Description: "Fluxer は Discord 互換のオープンなチャットサービスです。Bot トークンまたはユーザーセッショントークンで接続し、" +
			"サーバー（ギルド）・チャンネル・招待・メッセージを KNOTIA から管理できます。",
		Capabilities: []string{
			"communities.read", "communities.write", "channels.write", "invites.write",
			"members.read", "messages.read", "messages.write", "discover.read",
		},
		DocsURL: "https://docs.fluxer.com/http-api/authentication/",
		Notes: "Bot トークンは Fluxer の Developer 設定でアプリを作成して取得します（形式: <application_id>.<secret>）。" +
			"Bot を対象サーバーに招待してください。サーバー作成・招待参加はユーザーセッショントークンでのみ可能です。",
	}
}

// ---- OAuth stubs (Fluxer uses token credentials in KNOTIA) ----

func (p *fluxerProvider) Discover(context.Context, string) (ServerInfo, error) {
	return ServerInfo{}, fmt.Errorf("%w: Fluxer はトークン認証で接続します", ErrInvalidRequest)
}

func (p *fluxerProvider) AuthorizeURL(string, string, string, string, string, string) (string, error) {
	return "", ErrNotAvailable
}

func (p *fluxerProvider) ExchangeCode(context.Context, string, string, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *fluxerProvider) Refresh(context.Context, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *fluxerProvider) Revoke(context.Context, string, string, string) error {
	return nil
}

func (p *fluxerProvider) FetchMe(context.Context, string, string) (ExternalIdentity, error) {
	return ExternalIdentity{}, ErrNotAvailable
}

// ---- Wire types ----

type fluxerUser struct {
	ID            string  `json:"id"`
	Username      string  `json:"username"`
	Discriminator string  `json:"discriminator"`
	GlobalName    *string `json:"global_name"`
	Avatar        *string `json:"avatar"`
	Bot           bool    `json:"bot"`
}

type fluxerGuild struct {
	ID                     string          `json:"id"`
	Name                   string          `json:"name"`
	Description            string          `json:"description"`
	OwnerID                string          `json:"owner_id"`
	MemberCount            int             `json:"member_count"`
	ApproximateMemberCount int             `json:"approximate_member_count"`
	Channels               []fluxerChannel `json:"channels"`
}

type fluxerChannel struct {
	ID               string  `json:"id"`
	GuildID          string  `json:"guild_id"`
	Name             *string `json:"name"`
	Topic            *string `json:"topic"`
	Type             int     `json:"type"`
	Position         int     `json:"position"`
	ParentID         *string `json:"parent_id"`
	RateLimitPerUser int     `json:"rate_limit_per_user"`
}

type fluxerMessage struct {
	ID              string     `json:"id"`
	ChannelID       string     `json:"channel_id"`
	Author          fluxerUser `json:"author"`
	Content         string     `json:"content"`
	Timestamp       string     `json:"timestamp"`
	EditedTimestamp *string    `json:"edited_timestamp"`
	Attachments     []struct{} `json:"attachments"`
}

type fluxerInvite struct {
	Code                   string         `json:"code"`
	Uses                   *int           `json:"uses"`
	MaxUses                *int           `json:"max_uses"`
	ExpiresAt              *string        `json:"expires_at"`
	CreatedAt              string         `json:"created_at"`
	Revoked                bool           `json:"revoked"`
	ApproximateMemberCount int            `json:"approximate_member_count"`
	Channel                *fluxerChannel `json:"channel"`
	Inviter                *fluxerUser    `json:"inviter"`
}

type fluxerMember struct {
	User     fluxerUser `json:"user"`
	Nick     *string    `json:"nick"`
	Roles    []string   `json:"roles"`
	JoinedAt string     `json:"joined_at"`
}

func fluxerHandle(u fluxerUser) string {
	if u.Discriminator != "" && u.Discriminator != "0" {
		return u.Username + "#" + u.Discriminator
	}
	return u.Username
}

func fluxerDisplayName(u fluxerUser) string {
	if u.GlobalName != nil && strings.TrimSpace(*u.GlobalName) != "" {
		return *u.GlobalName
	}
	return u.Username
}

func fluxerDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func fluxerAuthHeader(token, kind string) string {
	if strings.EqualFold(kind, "user") {
		return "Bearer " + token
	}
	return "Bot " + token
}

func fluxerError(status int, body []byte) *UpstreamError {
	trimmed := bytes.TrimSpace(body)
	var flat struct {
		Code             string `json:"code"`
		Message          string `json:"message"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(trimmed, &flat) == nil {
		msg := flat.Message
		code := flat.Code
		if msg == "" {
			msg = flat.ErrorDescription
		}
		if code == "" {
			code = flat.Error
		}
		if msg == "" {
			msg = code
		}
		if msg != "" {
			return &UpstreamError{Status: status, Code: code, Message: msg}
		}
	}
	var nested struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(trimmed, &nested) == nil && (nested.Error.Code != "" || nested.Error.Message != "") {
		return &UpstreamError{Status: status, Code: nested.Error.Code, Message: nested.Error.Message}
	}
	msg := strings.TrimSpace(string(trimmed))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = fmt.Sprintf("Fluxer がステータス %d を返しました", status)
	}
	return &UpstreamError{Status: status, Message: msg}
}

// request performs a raw Fluxer HTTP request against an absolute URL.
func (p *fluxerProvider) request(ctx context.Context, method, rawURL, auth string, body []byte) (int, []byte, error) {
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", fluxerUserAgent)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, &UpstreamError{Status: http.StatusBadGateway, Code: "server_unreachable", Message: fmt.Sprintf("Fluxer に接続できません: %v", err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, linoaMaxResponseBytes))
	if err != nil {
		return resp.StatusCode, nil, &UpstreamError{Status: http.StatusBadGateway, Code: "read_failed", Message: fmt.Sprintf("Fluxer の応答読み取りに失敗しました: %v", err)}
	}
	return resp.StatusCode, raw, nil
}

func (p *fluxerProvider) discoverAPIBase(ctx context.Context, serverURL string) (string, error) {
	status, raw, err := p.request(ctx, http.MethodGet, strings.TrimRight(serverURL, "/")+"/.well-known/fluxer", "", nil)
	if err != nil {
		return "", err
	}
	if status >= 400 {
		return "", fluxerError(status, raw)
	}
	var doc struct {
		Endpoints struct {
			APIPublic string `json:"api_public"`
			API       string `json:"api"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_discovery", Message: "Fluxer のディスカバリ応答を解析できません"}
	}
	base := strings.TrimSpace(doc.Endpoints.APIPublic)
	if base == "" {
		base = strings.TrimSpace(doc.Endpoints.API)
	}
	if base == "" {
		return "", &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_discovery", Message: "Fluxer のディスカバリに API エンドポイントがありません"}
	}
	return strings.TrimRight(base, "/"), nil
}

func fluxerV1Base(apiBase string) string {
	base := strings.TrimRight(apiBase, "/")
	if strings.HasSuffix(base, "/v1") {
		return base
	}
	return base + "/v1"
}

func (p *fluxerProvider) call(ctx context.Context, conn *model.ExternalIntegration, method, path string, query url.Values, body any) ([]byte, error) {
	apiBase := strings.TrimSpace(conn.APIBase)
	if apiBase == "" {
		resolved, err := p.discoverAPIBase(ctx, conn.ServerURL)
		if err != nil {
			return nil, err
		}
		apiBase = resolved
	}
	rawURL := fluxerV1Base(apiBase) + path
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	status, raw, err := p.request(ctx, method, rawURL, fluxerAuthHeader(conn.AccessToken, conn.TokenKind), payload)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fluxerError(status, raw)
	}
	return raw, nil
}

// ConnectWithCredentials validates a Fluxer bot or user token and stores the
// resolved API base.
func (p *fluxerProvider) ConnectWithCredentials(ctx context.Context, in CredentialConnectInput) (*CredentialConnectResult, error) {
	serverURL, err := NormalizeServerURL(in.ServerURL)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(in.Secret)
	if token == "" {
		return nil, fmt.Errorf("%w: Fluxer のトークンを入力してください", ErrInvalidRequest)
	}
	if len(token) > 4096 || strings.ContainsAny(token, " \t\r\n") {
		return nil, fmt.Errorf("%w: Fluxer トークンの形式が不正です", ErrInvalidRequest)
	}
	kind := strings.ToLower(strings.TrimSpace(in.TokenKind))
	if kind == "" {
		kind = "bot"
	}
	if kind != "bot" && kind != "user" {
		return nil, fmt.Errorf("%w: token_kind must be bot or user", ErrInvalidRequest)
	}
	apiBase, err := p.discoverAPIBase(ctx, serverURL)
	if err != nil {
		return nil, err
	}
	rawURL := fluxerV1Base(apiBase) + "/users/@me"
	status, raw, err := p.request(ctx, http.MethodGet, rawURL, fluxerAuthHeader(token, kind), nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fluxerError(status, raw)
	}
	var user fluxerUser
	if err := json.Unmarshal(raw, &user); err != nil || user.ID == "" {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_user", Message: "Fluxer のユーザー情報を取得できません"}
	}
	return &CredentialConnectResult{
		ServerURL:           serverURL,
		APIBase:             apiBase,
		AuthMode:            "token",
		TokenKind:           kind,
		ExternalUserID:      user.ID,
		ExternalHandle:      fluxerHandle(user),
		ExternalDisplayName: fluxerDisplayName(user),
		Scope:               kind,
		AccessToken:         token,
	}, nil
}

func fluxerNormalizeGuild(g fluxerGuild) map[string]any {
	count := g.ApproximateMemberCount
	if count == 0 {
		count = g.MemberCount
	}
	out := map[string]any{
		"community_id": g.ID,
		"handle":       g.ID,
		"name":         g.Name,
		"description":  g.Description,
		"owner":        g.OwnerID,
		"member_count": count,
		"visibility":   "public",
		"join_policy":  "invite",
		"is_remote":    false,
		"permissions":  []string{},
	}
	return out
}

func fluxerIsTextChannel(ch fluxerChannel) bool {
	return ch.Type == 0 || ch.Type == 5
}

func fluxerNormalizeChannel(ch fluxerChannel) map[string]any {
	return map[string]any{
		"channel_id":       ch.ID,
		"name":             fluxerDeref(ch.Name),
		"topic":            fluxerDeref(ch.Topic),
		"position":         ch.Position,
		"visibility":       "public",
		"slowmode_seconds": ch.RateLimitPerUser,
	}
}

func fluxerEvent(m fluxerMessage) map[string]any {
	return map[string]any{
		"event_id":   m.ID,
		"channel_id": m.ChannelID,
		"type":       "message.created",
		"actor":      fluxerHandle(m.Author),
		"created_at": m.Timestamp,
		"payload": map[string]any{
			"content":     m.Content,
			"author_name": fluxerDisplayName(m.Author),
		},
	}
}

func fluxerNormalizeInvite(inv fluxerInvite) map[string]any {
	uses := 0
	if inv.Uses != nil {
		uses = *inv.Uses
	}
	url := "https://fluxer.gg/" + inv.Code
	return map[string]any{
		"invite_id":  inv.Code,
		"code":       inv.Code,
		"uses":       uses,
		"max_uses":   inv.MaxUses,
		"expires_at": inv.ExpiresAt,
		"created_at": inv.CreatedAt,
		"revoked":    inv.Revoked,
		"url":        url,
	}
}

func fluxerNormalizeMember(m fluxerMember) map[string]any {
	display := fluxerDisplayName(m.User)
	if m.Nick != nil && strings.TrimSpace(*m.Nick) != "" {
		display = *m.Nick
	}
	return map[string]any{
		"user": map[string]any{
			"user_id": m.User.ID,
			"handle":  fluxerHandle(m.User),
			"profile": map[string]any{"display_name": display},
		},
		"roles":           m.Roles,
		"home_server":     "fluxer",
		"joined_at":       m.JoinedAt,
		"timed_out_until": nil,
	}
}

func fluxerQueryInt(query url.Values, key string, def, min, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(query.Get(key)))
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func fluxerResourceParts(resource string) ([]string, error) {
	trimmed := strings.Trim(strings.TrimSpace(resource), "/")
	if trimmed == "" || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "?#\\") {
		return nil, fmt.Errorf("%w: invalid integration resource", ErrInvalidRequest)
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, len(parts))
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid integration resource", ErrInvalidRequest)
		}
		out[i] = decoded
	}
	return out, nil
}

func fluxerGetGuildChannels(ctx context.Context, p *fluxerProvider, conn *model.ExternalIntegration, guildID string) ([]fluxerChannel, error) {
	raw, err := p.call(ctx, conn, http.MethodGet, "/guilds/"+url.PathEscape(guildID)+"/channels", nil, nil)
	if err != nil {
		return nil, err
	}
	var channels []fluxerChannel
	if err := json.Unmarshal(raw, &channels); err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のチャンネル応答を解析できません"}
	}
	return channels, nil
}

// Do maps normalized chat resources onto the Fluxer REST API and normalizes
// responses for the KNOTIA workspace.
func (p *fluxerProvider) Do(ctx context.Context, conn *model.ExternalIntegration, method, resource string, query url.Values, body []byte, _ string) (json.RawMessage, error) {
	parts, err := fluxerResourceParts(resource)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if len(body) > 0 {
		_ = json.Unmarshal(body, &payload)
	}
	marshal := func(v any) (json.RawMessage, error) {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}

	if len(parts) == 1 && parts[0] == "me" && method == http.MethodGet {
		raw, err := p.call(ctx, conn, http.MethodGet, "/users/@me", nil, nil)
		if err != nil {
			return nil, err
		}
		var user fluxerUser
		if err := json.Unmarshal(raw, &user); err != nil {
			return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のユーザー応答を解析できません"}
		}
		return marshal(map[string]any{
			"user_id": user.ID, "handle": fluxerHandle(user), "display_name": fluxerDisplayName(user),
		})
	}

	if parts[0] == "discover" && len(parts) == 2 && parts[1] == "communities" && method == http.MethodGet {
		q := url.Values{}
		if v := strings.TrimSpace(query.Get("q")); v != "" {
			q.Set("query", v)
		}
		if v := strings.TrimSpace(query.Get("limit")); v != "" {
			q.Set("limit", v)
		}
		raw, err := p.call(ctx, conn, http.MethodGet, "/discovery/guilds", q, nil)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Guilds []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Description string `json:"description"`
				MemberCount int    `json:"member_count"`
			} `json:"guilds"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のディスカバリ応答を解析できません"}
		}
		list := make([]map[string]any, 0, len(doc.Guilds))
		for _, g := range doc.Guilds {
			list = append(list, map[string]any{
				"community_id": g.ID, "handle": g.ID, "name": g.Name, "description": g.Description,
				"member_count": g.MemberCount, "visibility": "public", "join_policy": "invite",
			})
		}
		return marshal(map[string]any{"communities": list})
	}

	if parts[0] == "communities" {
		if len(parts) == 1 {
			switch method {
			case http.MethodGet:
				raw, err := p.call(ctx, conn, http.MethodGet, "/users/@me/guilds", url.Values{"with_counts": []string{"true"}}, nil)
				if err != nil {
					return nil, err
				}
				var guilds []fluxerGuild
				if err := json.Unmarshal(raw, &guilds); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のサーバー一覧を解析できません"}
				}
				list := make([]map[string]any, 0, len(guilds))
				for _, g := range guilds {
					list = append(list, fluxerNormalizeGuild(g))
				}
				return marshal(map[string]any{"communities": list})
			case http.MethodPost:
				name, _ := payload["name"].(string)
				name = strings.TrimSpace(name)
				if name == "" {
					return nil, fmt.Errorf("%w: server name is required", ErrInvalidRequest)
				}
				raw, err := p.call(ctx, conn, http.MethodPost, "/guilds", nil, map[string]any{"name": name})
				if err != nil {
					return nil, err
				}
				var g fluxerGuild
				if err := json.Unmarshal(raw, &g); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のサーバー作成応答を解析できません"}
				}
				return marshal(map[string]any{"community": fluxerNormalizeGuild(g), "event": map[string]any{"type": "community.created"}})
			}
		}
		guildID := parts[1]
		if len(parts) == 2 {
			switch method {
			case http.MethodGet:
				raw, err := p.call(ctx, conn, http.MethodGet, "/guilds/"+url.PathEscape(guildID), nil, nil)
				if err != nil {
					return nil, err
				}
				var g fluxerGuild
				if err := json.Unmarshal(raw, &g); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のサーバー情報を解析できません"}
				}
				channels, err := fluxerGetGuildChannels(ctx, p, conn, guildID)
				if err != nil {
					return nil, err
				}
				norm := fluxerNormalizeGuild(g)
				chList := make([]map[string]any, 0)
				for _, ch := range channels {
					if fluxerIsTextChannel(ch) {
						chList = append(chList, fluxerNormalizeChannel(ch))
					}
				}
				sort.SliceStable(chList, func(i, j int) bool {
					return chList[i]["position"].(int) < chList[j]["position"].(int)
				})
				norm["channels"] = chList
				return marshal(map[string]any{"community": norm, "membership": map[string]any{}})
			case http.MethodPatch:
				update := map[string]any{}
				if v, ok := payload["name"].(string); ok && strings.TrimSpace(v) != "" {
					update["name"] = strings.TrimSpace(v)
				}
				if len(update) == 0 {
					return nil, fmt.Errorf("%w: server name is required", ErrInvalidRequest)
				}
				raw, err := p.call(ctx, conn, http.MethodPatch, "/guilds/"+url.PathEscape(guildID), nil, update)
				if err != nil {
					return nil, err
				}
				var g fluxerGuild
				if err := json.Unmarshal(raw, &g); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のサーバー更新応答を解析できません"}
				}
				return marshal(map[string]any{"community": fluxerNormalizeGuild(g), "event": map[string]any{"type": "community.updated"}})
			case http.MethodDelete:
				if _, err := p.call(ctx, conn, http.MethodPost, "/guilds/"+url.PathEscape(guildID)+"/delete", nil, map[string]any{}); err != nil {
					return nil, err
				}
				return marshal(map[string]any{"event": map[string]any{"type": "community.deleted"}})
			}
		}
		if len(parts) == 3 && parts[2] == "join" && method == http.MethodPost {
			code, _ := payload["invite_code"].(string)
			if strings.TrimSpace(code) != "" {
				if _, err := p.call(ctx, conn, http.MethodPost, "/invites/"+url.PathEscape(strings.TrimSpace(code)), nil, nil); err != nil {
					return nil, err
				}
				return marshal(map[string]any{"status": "joined"})
			}
			if _, err := p.call(ctx, conn, http.MethodPost, "/discovery/guilds/"+url.PathEscape(guildID)+"/join", nil, nil); err != nil {
				return nil, err
			}
			return marshal(map[string]any{"status": "joined"})
		}
		if len(parts) == 3 && parts[2] == "leave" {
			return nil, &UpstreamError{Status: http.StatusNotImplemented, Code: "not_supported", Message: "Fluxer ではサーバー退出操作は利用できません"}
		}
		if len(parts) == 3 && parts[2] == "channels" && method == http.MethodPost {
			name, _ := payload["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, fmt.Errorf("%w: channel name is required", ErrInvalidRequest)
			}
			create := map[string]any{"name": name, "type": 0}
			if topic, ok := payload["topic"].(string); ok && strings.TrimSpace(topic) != "" {
				create["topic"] = strings.TrimSpace(topic)
			}
			if slow, ok := payload["slowmode_seconds"].(float64); ok && slow > 0 {
				create["rate_limit_per_user"] = int(slow)
			}
			raw, err := p.call(ctx, conn, http.MethodPost, "/guilds/"+url.PathEscape(guildID)+"/channels", nil, create)
			if err != nil {
				return nil, err
			}
			var ch fluxerChannel
			if err := json.Unmarshal(raw, &ch); err != nil {
				return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のチャンネル作成応答を解析できません"}
			}
			return marshal(map[string]any{"channel": fluxerNormalizeChannel(ch), "event": map[string]any{"type": "channel.created"}})
		}
		if len(parts) == 3 && parts[2] == "invites" {
			switch method {
			case http.MethodGet:
				raw, err := p.call(ctx, conn, http.MethodGet, "/guilds/"+url.PathEscape(guildID)+"/invites", nil, nil)
				if err != nil {
					return nil, err
				}
				var invites []fluxerInvite
				if err := json.Unmarshal(raw, &invites); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer の招待一覧を解析できません"}
				}
				list := make([]map[string]any, 0, len(invites))
				for _, inv := range invites {
					list = append(list, fluxerNormalizeInvite(inv))
				}
				return marshal(map[string]any{"invites": list})
			case http.MethodPost:
				channels, err := fluxerGetGuildChannels(ctx, p, conn, guildID)
				if err != nil {
					return nil, err
				}
				channelID := ""
				for _, ch := range channels {
					if fluxerIsTextChannel(ch) {
						channelID = ch.ID
						break
					}
				}
				if channelID == "" {
					return nil, fmt.Errorf("%w: Fluxer サーバーにテキストチャンネルがありません", ErrInvalidRequest)
				}
				create := map[string]any{"max_uses": 0, "max_age": 0}
				if v, ok := payload["max_uses"].(float64); ok && v >= 0 {
					create["max_uses"] = int(v)
				}
				if v, ok := payload["expires_at"].(string); ok && strings.TrimSpace(v) != "" {
					if ts, err := parseIntegrationTimestamp(v); err == nil {
						seconds := int(ts.Sub(nowUTC()).Seconds())
						if seconds < 0 {
							seconds = 0
						}
						if seconds > 604800 {
							seconds = 604800
						}
						create["max_age"] = seconds
					}
				}
				raw, err := p.call(ctx, conn, http.MethodPost, "/channels/"+url.PathEscape(channelID)+"/invites", nil, create)
				if err != nil {
					return nil, err
				}
				var inv fluxerInvite
				if err := json.Unmarshal(raw, &inv); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer の招待作成応答を解析できません"}
				}
				return marshal(map[string]any{"invite": fluxerNormalizeInvite(inv)})
			}
		}
		if len(parts) == 4 && parts[2] == "invites" && method == http.MethodDelete {
			if _, err := p.call(ctx, conn, http.MethodDelete, "/invites/"+url.PathEscape(parts[3]), nil, nil); err != nil {
				return nil, err
			}
			return marshal(map[string]any{"ok": true})
		}
		if len(parts) == 3 && parts[2] == "members" && method == http.MethodGet {
			q := url.Values{"limit": []string{strconv.Itoa(fluxerQueryInt(query, "limit", 100, 1, 1000))}}
			raw, err := p.call(ctx, conn, http.MethodGet, "/guilds/"+url.PathEscape(guildID)+"/members", q, nil)
			if err != nil {
				return nil, err
			}
			var members []fluxerMember
			if err := json.Unmarshal(raw, &members); err != nil {
				return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のメンバー一覧を解析できません"}
			}
			list := make([]map[string]any, 0, len(members))
			for _, m := range members {
				list = append(list, fluxerNormalizeMember(m))
			}
			return marshal(map[string]any{"members": list, "next_cursor": nil})
		}
	}

	if parts[0] == "channels" && len(parts) >= 2 {
		channelID := parts[1]
		if len(parts) == 2 {
			switch method {
			case http.MethodPatch:
				update := map[string]any{}
				if v, ok := payload["name"].(string); ok && strings.TrimSpace(v) != "" {
					update["name"] = strings.TrimSpace(v)
				}
				if v, ok := payload["topic"]; ok {
					update["topic"] = v
				}
				if v, ok := payload["slowmode_seconds"].(float64); ok && v >= 0 {
					update["rate_limit_per_user"] = int(v)
				}
				if len(update) == 0 {
					return nil, fmt.Errorf("%w: no channel changes supplied", ErrInvalidRequest)
				}
				raw, err := p.call(ctx, conn, http.MethodPatch, "/channels/"+url.PathEscape(channelID), nil, update)
				if err != nil {
					return nil, err
				}
				var ch fluxerChannel
				if err := json.Unmarshal(raw, &ch); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のチャンネル更新応答を解析できません"}
				}
				return marshal(map[string]any{"channel": fluxerNormalizeChannel(ch), "event": map[string]any{"type": "channel.updated"}})
			case http.MethodDelete:
				if _, err := p.call(ctx, conn, http.MethodDelete, "/channels/"+url.PathEscape(channelID), nil, nil); err != nil {
					return nil, err
				}
				return marshal(map[string]any{"event": map[string]any{"type": "channel.deleted"}})
			}
		}
		if len(parts) == 3 && parts[2] == "topics" {
			return nil, &UpstreamError{Status: http.StatusNotImplemented, Code: "not_supported", Message: "Fluxer はトピック機能に対応していません"}
		}
		if len(parts) == 3 && parts[2] == "messages" {
			switch method {
			case http.MethodGet:
				limit := fluxerQueryInt(query, "limit", 50, 1, 100)
				q := url.Values{"limit": []string{strconv.Itoa(limit)}}
				raw, err := p.call(ctx, conn, http.MethodGet, "/channels/"+url.PathEscape(channelID)+"/messages", q, nil)
				if err != nil {
					return nil, err
				}
				var messages []fluxerMessage
				if err := json.Unmarshal(raw, &messages); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のメッセージ一覧を解析できません"}
				}
				sort.SliceStable(messages, func(i, j int) bool {
					if messages[i].Timestamp != messages[j].Timestamp {
						return messages[i].Timestamp < messages[j].Timestamp
					}
					ai, _ := strconv.ParseUint(messages[i].ID, 10, 64)
					aj, _ := strconv.ParseUint(messages[j].ID, 10, 64)
					return ai < aj
				})
				events := make([]map[string]any, 0, len(messages))
				for _, m := range messages {
					events = append(events, fluxerEvent(m))
				}
				return marshal(map[string]any{"events": events})
			case http.MethodPost:
				content, _ := payload["content"].(string)
				content = strings.TrimSpace(content)
				if content == "" {
					return nil, fmt.Errorf("%w: message content is required", ErrInvalidRequest)
				}
				raw, err := p.call(ctx, conn, http.MethodPost, "/channels/"+url.PathEscape(channelID)+"/messages", nil, map[string]any{"content": content})
				if err != nil {
					return nil, err
				}
				var m fluxerMessage
				if err := json.Unmarshal(raw, &m); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Fluxer のメッセージ送信応答を解析できません"}
				}
				return marshal(map[string]any{"event": fluxerEvent(m)})
			}
		}
	}

	if parts[0] == "messages" && len(parts) == 2 && method == http.MethodDelete {
		channelID := strings.TrimSpace(query.Get("channel_id"))
		if channelID == "" {
			return nil, fmt.Errorf("%w: channel_id is required to delete a Fluxer message", ErrInvalidRequest)
		}
		if _, err := p.call(ctx, conn, http.MethodDelete, "/channels/"+url.PathEscape(channelID)+"/messages/"+url.PathEscape(parts[1]), nil, nil); err != nil {
			return nil, err
		}
		return marshal(map[string]any{"event": map[string]any{"type": "message.deleted", "target_event_id": parts[1]}})
	}

	return nil, fmt.Errorf("%w: unsupported Fluxer resource %s %s", ErrInvalidRequest, method, resource)
}

var (
	_ Provider           = (*fluxerProvider)(nil)
	_ CredentialProvider = (*fluxerProvider)(nil)
)
