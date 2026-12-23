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
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const zulipUserAgent = "KNOTIA (+https://github.com/Keychrom/KNOTIA)"

// zulipProvider integrates Zulip through email + API key HTTP Basic auth.
// Zulip channels (streams) are exposed as the single organization community's
// channels, with topic-aware message listing/sending.
type zulipProvider struct {
	client *http.Client
}

func newZulipProvider(client *http.Client) *zulipProvider {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &zulipProvider{client: client}
}

func (p *zulipProvider) Descriptor() Descriptor {
	return Descriptor{
		ID:       ProviderZulip,
		Name:     "Zulip",
		Status:   "available",
		AuthType: "api_key",
		Description: "トピックベースのオープンソースチームチャット。Zulip のメールアドレスと API キーで接続し、" +
			"チャンネル（ストリーム）の閲覧・作成・編集、トピックごとのメッセージ送信・削除ができます。",
		Capabilities: []string{
			"communities.read", "channels.write", "topics.read", "messages.read", "messages.write", "members.read",
		},
		DocsURL: "https://zulip.com/api/",
		Notes: "API キーは Zulip の「設定 → アカウントとプライバシー → API キー」で取得できます（Bot の場合は Bot のメールアドレスと API キー）。" +
			"API キーは Basic 認証で Zulip サーバーにのみ送信されます。",
	}
}

// ---- OAuth stubs (Zulip uses email + API key) ----

func (p *zulipProvider) Discover(context.Context, string) (ServerInfo, error) {
	return ServerInfo{}, fmt.Errorf("%w: Zulip はメールアドレスと API キーで接続します", ErrInvalidRequest)
}

func (p *zulipProvider) AuthorizeURL(string, string, string, string, string, string) (string, error) {
	return "", ErrNotAvailable
}

func (p *zulipProvider) ExchangeCode(context.Context, string, string, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *zulipProvider) Refresh(context.Context, string, string, string) (TokenSet, error) {
	return TokenSet{}, ErrNotAvailable
}

func (p *zulipProvider) Revoke(context.Context, string, string, string) error {
	return nil
}

func (p *zulipProvider) FetchMe(context.Context, string, string) (ExternalIdentity, error) {
	return ExternalIdentity{}, ErrNotAvailable
}

// ---- Wire types ----

type zulipSubscription struct {
	StreamID    int    `json:"stream_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	InviteOnly  bool   `json:"invite_only"`
	IsArchived  bool   `json:"is_archived"`
	Color       string `json:"color"`
}

type zulipMessage struct {
	ID             int64  `json:"id"`
	SenderID       int64  `json:"sender_id"`
	SenderEmail    string `json:"sender_email"`
	SenderFullName string `json:"sender_full_name"`
	Content        string `json:"content"`
	Subject        string `json:"subject"`
	Timestamp      int64  `json:"timestamp"`
	Type           string `json:"type"`
	StreamID       int    `json:"stream_id"`
}

type zulipUser struct {
	UserID    int    `json:"user_id"`
	Email     string `json:"email"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url"`
	IsBot     bool   `json:"is_bot"`
	IsAdmin   bool   `json:"is_admin"`
}

func zulipError(status int, body []byte) *UpstreamError {
	trimmed := bytes.TrimSpace(body)
	var doc struct {
		Result string `json:"result"`
		Msg    string `json:"msg"`
		Code   string `json:"code"`
	}
	if json.Unmarshal(trimmed, &doc) == nil && (doc.Msg != "" || doc.Code != "") {
		code := doc.Code
		if code == "" {
			code = "zulip_error"
		}
		msg := doc.Msg
		if msg == "" {
			msg = code
		}
		return &UpstreamError{Status: status, Code: code, Message: msg}
	}
	msg := strings.TrimSpace(string(trimmed))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = fmt.Sprintf("Zulip がステータス %d を返しました", status)
	}
	return &UpstreamError{Status: status, Message: msg}
}

func zulipAPIBase(conn *model.ExternalIntegration) string {
	base := strings.TrimRight(strings.TrimSpace(conn.APIBase), "/")
	if base != "" {
		return base
	}
	return strings.TrimRight(strings.TrimSpace(conn.ServerURL), "/") + "/api/v1"
}

// request performs a Zulip REST request and returns the JSON body.
func (p *zulipProvider) request(ctx context.Context, conn *model.ExternalIntegration, method, apiPath string, query, form url.Values) (json.RawMessage, error) {
	rawURL := zulipAPIBase(conn) + apiPath
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}
	var reader io.Reader
	if form != nil {
		reader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(conn.CredentialUser, conn.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", zulipUserAgent)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "server_unreachable", Message: fmt.Sprintf("Zulip サーバーに接続できません: %v", err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, linoaMaxResponseBytes))
	if err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "read_failed", Message: fmt.Sprintf("Zulip の応答読み取りに失敗しました: %v", err)}
	}
	if resp.StatusCode >= 400 {
		return nil, zulipError(resp.StatusCode, raw)
	}
	// Zulip returns {"result":"error","msg":...} with status 200 in some cases.
	var envelope struct {
		Result string `json:"result"`
		Msg    string `json:"msg"`
		Code   string `json:"code"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Result == "error" {
		return nil, zulipError(http.StatusBadRequest, raw)
	}
	return json.RawMessage(raw), nil
}

// ConnectWithCredentials validates a Zulip email + API key pair.
func (p *zulipProvider) ConnectWithCredentials(ctx context.Context, in CredentialConnectInput) (*CredentialConnectResult, error) {
	serverURL, err := NormalizeServerURL(in.ServerURL)
	if err != nil {
		return nil, err
	}
	email := strings.TrimSpace(in.Username)
	if email == "" {
		return nil, fmt.Errorf("%w: Zulip のメールアドレスを入力してください", ErrInvalidRequest)
	}
	apiKey := strings.TrimSpace(in.Secret)
	if apiKey == "" {
		return nil, fmt.Errorf("%w: Zulip の API キーを入力してください", ErrInvalidRequest)
	}
	if strings.ContainsAny(email, " \t\r\n") || strings.ContainsAny(apiKey, " \t\r\n") || len(apiKey) > 2048 {
		return nil, fmt.Errorf("%w: Zulip の認証情報の形式が不正です", ErrInvalidRequest)
	}
	apiBase := strings.TrimRight(serverURL, "/") + "/api/v1"
	temp := &model.ExternalIntegration{
		ServerURL:      serverURL,
		APIBase:        apiBase,
		AuthMode:       "api_key",
		TokenKind:      "api_key",
		CredentialUser: email,
		AccessToken:    apiKey,
	}
	raw, err := p.request(ctx, temp, http.MethodGet, "/users/me", nil, nil)
	if err != nil {
		return nil, err
	}
	var user zulipUser
	if err := json.Unmarshal(raw, &user); err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_user", Message: "Zulip のユーザー情報を解析できません"}
	}
	handle := user.Email
	if handle == "" {
		handle = email
	}
	display := user.FullName
	if display == "" {
		display = handle
	}
	return &CredentialConnectResult{
		ServerURL:           serverURL,
		APIBase:             apiBase,
		AuthMode:            "api_key",
		TokenKind:           "api_key",
		CredentialUser:      email,
		ExternalUserID:      strconv.Itoa(user.UserID),
		ExternalHandle:      handle,
		ExternalDisplayName: display,
		ExternalAvatarURL:   user.AvatarURL,
		Scope:               "api_key",
		AccessToken:         apiKey,
	}, nil
}

func (p *zulipProvider) listSubscriptions(ctx context.Context, conn *model.ExternalIntegration) ([]zulipSubscription, error) {
	raw, err := p.request(ctx, conn, http.MethodGet, "/users/me/subscriptions", url.Values{"include_subscribers": []string{"false"}}, nil)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Subscriptions []zulipSubscription `json:"subscriptions"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Zulip のチャンネル一覧を解析できません"}
	}
	return doc.Subscriptions, nil
}

func zulipNormalizeChannel(sub zulipSubscription, position int) map[string]any {
	visibility := "public"
	if sub.InviteOnly {
		visibility = "private"
	}
	return map[string]any{
		"channel_id":       strconv.Itoa(sub.StreamID),
		"name":             sub.Name,
		"topic":            sub.Description,
		"position":         position,
		"visibility":       visibility,
		"slowmode_seconds": 0,
	}
}

func zulipOrgName(conn *model.ExternalIntegration) string {
	u, err := url.Parse(conn.ServerURL)
	if err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "Zulip"
}

func (p *zulipProvider) orgCommunity(ctx context.Context, conn *model.ExternalIntegration) (map[string]any, []zulipSubscription, error) {
	subs, err := p.listSubscriptions(ctx, conn)
	if err != nil {
		return nil, nil, err
	}
	channels := make([]map[string]any, 0, len(subs))
	for i, sub := range subs {
		if sub.IsArchived {
			continue
		}
		channels = append(channels, zulipNormalizeChannel(sub, i))
	}
	org := map[string]any{
		"community_id": "org",
		"handle":       conn.ServerURL,
		"name":         zulipOrgName(conn),
		"description":  "Zulip organization",
		"owner":        conn.ExternalHandle,
		"member_count": 0,
		"visibility":   "public",
		"join_policy":  "invite",
		"permissions":  []string{"manage_channels"},
		"channels":     channels,
	}
	return org, subs, nil
}

func (p *zulipProvider) channelView(ctx context.Context, conn *model.ExternalIntegration, streamID int) (map[string]any, error) {
	subs, err := p.listSubscriptions(ctx, conn)
	if err != nil {
		return nil, err
	}
	for i, sub := range subs {
		if sub.StreamID == streamID {
			return zulipNormalizeChannel(sub, i), nil
		}
	}
	return nil, &UpstreamError{Status: http.StatusNotFound, Code: "not_found", Message: "Zulip チャンネルが見つかりません"}
}

func zulipNormalizeMessage(m zulipMessage) map[string]any {
	actor := m.SenderEmail
	if actor == "" {
		actor = strconv.FormatInt(m.SenderID, 10)
	}
	created := time.Unix(m.Timestamp, 0).UTC().Format(time.RFC3339)
	if m.Timestamp == 0 {
		created = time.Now().UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"event_id":   strconv.FormatInt(m.ID, 10),
		"type":       "message.created",
		"actor":      actor,
		"created_at": created,
		"payload": map[string]any{
			"content":     m.Content,
			"topic":       m.Subject,
			"author_name": m.SenderFullName,
		},
	}
}

// Do maps normalized chat resources onto Zulip REST endpoints.
func (p *zulipProvider) Do(ctx context.Context, conn *model.ExternalIntegration, method, resource string, query url.Values, body []byte, _ string) (json.RawMessage, error) {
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
	notSupported := func() (json.RawMessage, error) {
		return nil, &UpstreamError{Status: http.StatusNotImplemented, Code: "not_supported", Message: "Zulip ではこの操作は利用できません"}
	}

	if len(parts) == 1 && parts[0] == "me" && method == http.MethodGet {
		raw, err := p.request(ctx, conn, http.MethodGet, "/users/me", nil, nil)
		if err != nil {
			return nil, err
		}
		var user zulipUser
		if err := json.Unmarshal(raw, &user); err != nil {
			return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Zulip のユーザー応答を解析できません"}
		}
		handle := user.Email
		if handle == "" {
			handle = conn.ExternalHandle
		}
		display := user.FullName
		if display == "" {
			display = conn.ExternalDisplayName
		}
		return marshal(map[string]any{
			"user_id": strconv.Itoa(user.UserID), "handle": handle, "display_name": display,
			"avatar_url": user.AvatarURL, "is_admin": user.IsAdmin, "is_bot": user.IsBot,
		})
	}

	if parts[0] == "discover" && len(parts) == 2 && parts[1] == "communities" {
		return marshal(map[string]any{"communities": []any{}})
	}

	if parts[0] == "communities" {
		if len(parts) == 1 && method == http.MethodGet {
			org, _, err := p.orgCommunity(ctx, conn)
			if err != nil {
				return nil, err
			}
			return marshal(map[string]any{"communities": []any{org}})
		}
		communityID := parts[1]
		if len(parts) == 2 && method == http.MethodGet {
			if communityID != "org" {
				return nil, &UpstreamError{Status: http.StatusNotFound, Code: "not_found", Message: "Zulip コミュニティが見つかりません"}
			}
			org, _, err := p.orgCommunity(ctx, conn)
			if err != nil {
				return nil, err
			}
			return marshal(map[string]any{"community": org, "membership": map[string]any{}})
		}
		if communityID != "org" {
			return notSupported()
		}
		if len(parts) == 3 && parts[2] == "channels" && method == http.MethodPost {
			name, _ := payload["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, fmt.Errorf("%w: channel name is required", ErrInvalidRequest)
			}
			description, _ := payload["topic"].(string)
			form := url.Values{"name": []string{name}}
			if strings.TrimSpace(description) != "" {
				form.Set("description", strings.TrimSpace(description))
			}
			// Zulip 11+ has /channels/create; older servers create via subscribe.
			if _, createErr := p.request(ctx, conn, http.MethodPost, "/channels/create", nil, form); createErr != nil {
				up, isUp := createErr.(*UpstreamError)
				if !isUp || (up.Status != http.StatusNotFound && up.Status != http.StatusMethodNotAllowed) {
					return nil, createErr
				}
				subPayload, _ := json.Marshal([]map[string]string{{"name": name, "description": strings.TrimSpace(description)}})
				subscribeForm := url.Values{"subscriptions": []string{string(subPayload)}}
				if _, subErr := p.request(ctx, conn, http.MethodPost, "/users/me/subscriptions", nil, subscribeForm); subErr != nil {
					return nil, subErr
				}
			}
			subs, err := p.listSubscriptions(ctx, conn)
			if err != nil {
				return nil, err
			}
			for i, sub := range subs {
				if strings.EqualFold(sub.Name, name) {
					return marshal(map[string]any{"channel": zulipNormalizeChannel(sub, i), "event": map[string]any{"type": "channel.created"}})
				}
			}
			return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "not_found", Message: "作成した Zulip チャンネルを確認できません"}
		}
		if len(parts) == 3 && parts[2] == "members" && method == http.MethodGet {
			raw, err := p.request(ctx, conn, http.MethodGet, "/users", nil, nil)
			if err != nil {
				return nil, err
			}
			var doc struct {
				Members []zulipUser `json:"members"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Zulip のユーザー一覧を解析できません"}
			}
			host := zulipOrgName(conn)
			list := make([]map[string]any, 0, len(doc.Members))
			for _, u := range doc.Members {
				display := u.FullName
				if display == "" {
					display = u.Email
				}
				list = append(list, map[string]any{
					"user": map[string]any{
						"user_id": strconv.Itoa(u.UserID),
						"handle":  u.Email,
						"profile": map[string]any{"display_name": display},
					},
					"roles":           []string{},
					"home_server":     host,
					"joined_at":       "",
					"timed_out_until": nil,
				})
			}
			return marshal(map[string]any{"members": list, "next_cursor": nil})
		}
		return notSupported()
	}

	if parts[0] == "channels" && len(parts) >= 2 {
		streamID, convErr := strconv.Atoi(parts[1])
		if convErr != nil || streamID <= 0 {
			return nil, fmt.Errorf("%w: invalid Zulip channel id", ErrInvalidRequest)
		}
		if len(parts) == 2 {
			switch method {
			case http.MethodPatch:
				form := url.Values{}
				if v, ok := payload["name"].(string); ok && strings.TrimSpace(v) != "" {
					form.Set("new_name", strings.TrimSpace(v))
				}
				if v, ok := payload["topic"]; ok {
					if s, ok := v.(string); ok {
						form.Set("description", s)
					}
				}
				if len(form) == 0 {
					return nil, fmt.Errorf("%w: no channel changes supplied", ErrInvalidRequest)
				}
				if _, err := p.request(ctx, conn, http.MethodPatch, "/streams/"+strconv.Itoa(streamID), nil, form); err != nil {
					return nil, err
				}
				ch, err := p.channelView(ctx, conn, streamID)
				if err != nil {
					return nil, err
				}
				return marshal(map[string]any{"channel": ch, "event": map[string]any{"type": "channel.updated"}})
			case http.MethodDelete:
				if _, err := p.request(ctx, conn, http.MethodDelete, "/streams/"+strconv.Itoa(streamID), nil, nil); err != nil {
					return nil, err
				}
				return marshal(map[string]any{"event": map[string]any{"type": "channel.deleted"}})
			}
		}
		if len(parts) == 3 && parts[2] == "topics" && method == http.MethodGet {
			raw, err := p.request(ctx, conn, http.MethodGet, "/users/me/"+strconv.Itoa(streamID)+"/topics", url.Values{"allow_empty_topic_name": []string{"true"}}, nil)
			if err != nil {
				return nil, err
			}
			var doc struct {
				Topics []struct {
					Name  string `json:"name"`
					MaxID int64  `json:"max_id"`
				} `json:"topics"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Zulip のトピック一覧を解析できません"}
			}
			topics := make([]map[string]any, 0, len(doc.Topics))
			for _, t := range doc.Topics {
				name := t.Name
				if strings.TrimSpace(name) == "" {
					name = "(no topic)"
				}
				topics = append(topics, map[string]any{"name": name, "max_id": t.MaxID})
			}
			return marshal(map[string]any{"topics": topics})
		}
		if len(parts) == 3 && parts[2] == "messages" {
			switch method {
			case http.MethodGet:
				subs, err := p.listSubscriptions(ctx, conn)
				if err != nil {
					return nil, err
				}
				streamName := ""
				for _, sub := range subs {
					if sub.StreamID == streamID {
						streamName = sub.Name
						break
					}
				}
				if streamName == "" {
					return nil, &UpstreamError{Status: http.StatusNotFound, Code: "not_found", Message: "Zulip チャンネルが見つかりません"}
				}
				narrow := []map[string]string{{"operator": "stream", "operand": streamName}}
				topic := strings.TrimSpace(query.Get("topic"))
				if topic != "" && topic != "(no topic)" {
					narrow = append(narrow, map[string]string{"operator": "topic", "operand": topic})
				}
				narrowJSON, _ := json.Marshal(narrow)
				limit := fluxerQueryInt(query, "limit", 50, 1, 200)
				q := url.Values{
					"anchor":                 []string{"newest"},
					"num_before":             []string{strconv.Itoa(limit)},
					"num_after":              []string{"0"},
					"apply_markdown":         []string{"false"},
					"client_gravatar":        []string{"false"},
					"allow_empty_topic_name": []string{"true"},
					"narrow":                 []string{string(narrowJSON)},
				}
				raw, err := p.request(ctx, conn, http.MethodGet, "/messages", q, nil)
				if err != nil {
					return nil, err
				}
				var doc struct {
					Messages []zulipMessage `json:"messages"`
				}
				if err := json.Unmarshal(raw, &doc); err != nil {
					return nil, &UpstreamError{Status: http.StatusBadGateway, Code: "invalid_response", Message: "Zulip のメッセージ一覧を解析できません"}
				}
				sort.SliceStable(doc.Messages, func(i, j int) bool { return doc.Messages[i].ID < doc.Messages[j].ID })
				events := make([]map[string]any, 0, len(doc.Messages))
				for _, m := range doc.Messages {
					events = append(events, zulipNormalizeMessage(m))
				}
				return marshal(map[string]any{"events": events})
			case http.MethodPost:
				content, _ := payload["content"].(string)
				content = strings.TrimSpace(content)
				if content == "" {
					return nil, fmt.Errorf("%w: message content is required", ErrInvalidRequest)
				}
				topic, _ := payload["topic"].(string)
				topic = strings.TrimSpace(topic)
				if topic == "" {
					topic = "general"
				}
				form := url.Values{
					"type":    []string{"stream"},
					"to":      []string{strconv.Itoa(streamID)},
					"topic":   []string{topic},
					"content": []string{content},
				}
				raw, err := p.request(ctx, conn, http.MethodPost, "/messages", nil, form)
				if err != nil {
					return nil, err
				}
				var sent struct {
					ID int64 `json:"id"`
				}
				_ = json.Unmarshal(raw, &sent)
				eventID := strconv.FormatInt(sent.ID, 10)
				if sent.ID == 0 {
					eventID = "zulip-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				}
				actor := conn.ExternalHandle
				return marshal(map[string]any{"event": map[string]any{
					"event_id": eventID, "channel_id": strconv.Itoa(streamID), "type": "message.created",
					"actor": actor, "created_at": time.Now().UTC().Format(time.RFC3339),
					"payload": map[string]any{"content": content, "topic": topic, "author_name": conn.ExternalDisplayName},
				}})
			}
		}
	}

	if parts[0] == "messages" && len(parts) == 2 && method == http.MethodDelete {
		if _, err := p.request(ctx, conn, http.MethodDelete, "/messages/"+url.PathEscape(parts[1]), nil, nil); err != nil {
			return nil, err
		}
		return marshal(map[string]any{"event": map[string]any{"type": "message.deleted", "target_event_id": parts[1]}})
	}

	return notSupported()
}

var (
	_ Provider           = (*zulipProvider)(nil)
	_ CredentialProvider = (*zulipProvider)(nil)
)
