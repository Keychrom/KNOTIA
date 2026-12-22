// Package matrix implements a read-only KNOTIA adapter for Matrix: homeserver
// discovery, public room directory, room message reads and profile lookup.
// Room message reads use an access token (configured or obtained through guest
// registration when the homeserver allows it).
package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	// DefaultHomeserver is used when no admin-managed Matrix homeserver relay is configured.
	DefaultHomeserver = "https://matrix.org"
	defaultTimeout    = 15 * time.Second
	maxResponseBytes  = 4 << 20
	userAgent         = "KNOTIA/0.8 (+Matrix reader)"
)

// Room is a Matrix public room directory entry.
type Room struct {
	ID             string `json:"room_id"`
	Server         string `json:"server,omitempty"`
	Name           string `json:"name"`
	Topic          string `json:"topic"`
	AvatarURL      string `json:"avatar_url"`
	CanonicalAlias string `json:"canonical_alias"`
	WorldReadable  bool   `json:"world_readable"`
	GuestCanJoin   bool   `json:"guest_can_join"`
	JoinedMembers  int    `json:"num_joined_members"`
	RoomType       string `json:"room_type"`
}

// RoomEvent is one Matrix client event in a room timeline.
type RoomEvent struct {
	EventID        string          `json:"event_id"`
	Type           string          `json:"type"`
	Sender         string          `json:"sender"`
	RoomID         string          `json:"room_id"`
	OriginServerTS int64           `json:"origin_server_ts"`
	Content        json.RawMessage `json:"content"`
}

type messageContent struct {
	MsgType  string `json:"msgtype"`
	Body     string `json:"body"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Info     *struct {
		Mimetype string `json:"mimetype"`
		Width    int    `json:"w"`
		Height   int    `json:"h"`
	} `json:"info"`
	RelatesTo *struct {
		InReplyTo *struct {
			EventID string `json:"event_id"`
		} `json:"m.in_reply_to"`
	} `json:"relates_to"`
	Mentions *struct {
		UserIDs []string `json:"user_ids"`
	} `json:"m.mentions"`
}

// Adapter implements read-only Matrix federation.
type Adapter struct {
	mu          sync.RWMutex
	baseURLs    []string
	accessToken string
	client      *http.Client
	now         func() time.Time

	guestMu     sync.Mutex
	guestTokens map[string]string
	guestFailed map[string]bool
}

var _ adapter.Adapter = (*Adapter)(nil)

// New returns a Matrix adapter pointed at matrix.org.
func New() *Adapter { return NewWithOptions(nil, "") }

// NewWithOptions creates a Matrix adapter.
func NewWithOptions(client *http.Client, homeserver string) *Adapter {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	if strings.TrimSpace(homeserver) == "" {
		homeserver = DefaultHomeserver
	}
	return &Adapter{
		baseURLs:    normalizeServers([]string{homeserver}),
		client:      client,
		now:         time.Now,
		guestTokens: make(map[string]string),
		guestFailed: make(map[string]bool),
	}
}

func normalizeServers(urls []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" || seen[u] {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) == 0 {
		out = []string{DefaultHomeserver}
	}
	return out
}

// Protocol returns the Matrix protocol identifier.
func (a *Adapter) Protocol() model.Protocol { return model.ProtocolMatrix }

// Capabilities declares Matrix read support and limitations.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolMatrix,
		DisplayName: "Matrix",
		Supports: map[adapter.Capability]adapter.SupportLevel{
			adapter.CapFetchProfile:  adapter.SupportFull,
			adapter.CapFetchPost:     adapter.SupportFull,
			adapter.CapPublish:       adapter.SupportUnsupported,
			adapter.CapReply:         adapter.SupportUnsupported,
			adapter.CapFollow:        adapter.SupportUnsupported,
			adapter.CapLike:          adapter.SupportUnsupported,
			adapter.CapEmojiReaction: adapter.SupportUnsupported,
			adapter.CapRepost:        adapter.SupportUnsupported,
			adapter.CapQuote:         adapter.SupportUnsupported,
			adapter.CapEdit:          adapter.SupportUnsupported,
			adapter.CapDelete:        adapter.SupportUnsupported,
			adapter.CapSearch:        adapter.SupportUnsupported,
			adapter.CapPoll:          adapter.SupportUnsupported,
		},
		Visibilities: []model.Visibility{model.VisibilityPublic},
		Notes: map[adapter.Capability]string{
			adapter.CapFetchProfile: "Reads Matrix public profiles and converts mxc:// avatars to media URLs.",
			adapter.CapFetchPost:    "Reads public room messages with a homeserver access token or guest token; supports text, notice, emote, image, file, video, audio and replies.",
			adapter.CapPublish:      "The server-side adapter is read-only; join/send/reply/media writes are performed by the browser Matrix client with a client-held access token.",
		},
	}, nil
}

// SetBaseURLs replaces the homeserver base URLs. An empty list falls back to matrix.org.
func (a *Adapter) SetBaseURLs(urls []string) {
	a.mu.Lock()
	a.baseURLs = normalizeServers(urls)
	a.mu.Unlock()
}

// BaseURLs returns the configured homeserver base URLs.
func (a *Adapter) BaseURLs() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]string(nil), a.baseURLs...)
}

// SetAccessToken configures the access token used for room message reads.
func (a *Adapter) SetAccessToken(token string) {
	a.mu.Lock()
	a.accessToken = strings.TrimSpace(token)
	a.mu.Unlock()
	a.guestMu.Lock()
	a.guestTokens = make(map[string]string)
	a.guestFailed = make(map[string]bool)
	a.guestMu.Unlock()
}

func (a *Adapter) token() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.accessToken
}

func (a *Adapter) mediaURL(baseURL, mxc string) string {
	mxc = strings.TrimSpace(mxc)
	if !strings.HasPrefix(mxc, "mxc://") {
		return mxc
	}
	rest := strings.TrimPrefix(mxc, "mxc://")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return mxc
	}
	return strings.TrimRight(baseURL, "/") + "/_matrix/media/v3/download/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
}

func (a *Adapter) doJSON(ctx context.Context, method, endpoint string, body any, bearer string, out any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("matrix: %s %s: %w", method, endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(data, out); err != nil {
			return data, resp.StatusCode, fmt.Errorf("matrix: decode response: %w", err)
		}
	}
	return data, resp.StatusCode, nil
}

func (a *Adapter) accessTokenFor(ctx context.Context, baseURL string) (string, error) {
	if t := a.token(); t != "" {
		return t, nil
	}
	a.guestMu.Lock()
	if t := a.guestTokens[baseURL]; t != "" {
		a.guestMu.Unlock()
		return t, nil
	}
	if a.guestFailed[baseURL] {
		a.guestMu.Unlock()
		return "", fmt.Errorf("matrix: guest registration unavailable on %s", baseURL)
	}
	a.guestMu.Unlock()
	var out struct {
		AccessToken string `json:"access_token"`
		UserID      string `json:"user_id"`
	}
	data, status, err := a.doJSON(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/_matrix/client/v3/register?kind=guest", map[string]any{}, "", &out)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 || out.AccessToken == "" {
		a.guestMu.Lock()
		a.guestFailed[baseURL] = true
		a.guestMu.Unlock()
		return "", fmt.Errorf("matrix: guest registration unavailable (status %d): %s", status, strings.TrimSpace(string(data)))
	}
	a.guestMu.Lock()
	a.guestTokens[baseURL] = out.AccessToken
	a.guestMu.Unlock()
	return out.AccessToken, nil
}

// ListPublicRooms fetches public rooms from a homeserver.
func (a *Adapter) ListPublicRooms(ctx context.Context, baseURL string) ([]Room, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("matrix: empty homeserver URL")
	}
	var page struct {
		Chunk []Room `json:"chunk"`
	}
	data, status, err := a.doJSON(ctx, http.MethodGet, baseURL+"/_matrix/client/v3/publicRooms?limit=50", nil, "", &page)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("matrix: publicRooms status %d: %s", status, strings.TrimSpace(string(data)))
	}
	for i := range page.Chunk {
		page.Chunk[i].Server = baseURL
		page.Chunk[i].AvatarURL = a.mediaURL(baseURL, page.Chunk[i].AvatarURL)
	}
	return page.Chunk, nil
}

// RoomMessages fetches recent message events from a room.
func (a *Adapter) RoomMessages(ctx context.Context, baseURL, roomID string, limit int) ([]RoomEvent, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if limit <= 0 {
		limit = 20
	}
	token, err := a.accessTokenFor(ctx, baseURL)
	if err != nil {
		return nil, err
	}
	endpoint := baseURL + "/_matrix/client/v3/rooms/" + url.PathEscape(roomID) +
		fmt.Sprintf("/messages?dir=b&limit=%d", limit)
	var page struct {
		Chunk []RoomEvent `json:"chunk"`
	}
	data, status, err := a.doJSON(ctx, http.MethodGet, endpoint, nil, token, &page)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("matrix: room messages status %d: %s", status, strings.TrimSpace(string(data)))
	}
	out := make([]RoomEvent, 0, len(page.Chunk))
	for _, ev := range page.Chunk {
		if ev.Type != "m.room.message" || ev.EventID == "" || ev.Sender == "" {
			continue
		}
		if ev.RoomID == "" {
			ev.RoomID = roomID
		}
		out = append(out, ev)
	}
	return out, nil
}

// FetchProfile resolves a Matrix user profile.
func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(identifier), "matrix:"))
	if id == "" {
		return nil, fmt.Errorf("%w: empty Matrix user ID", adapter.ErrNotFound)
	}
	var lastErr error
	for _, base := range a.BaseURLs() {
		var doc struct {
			DisplayName *string `json:"displayname"`
			AvatarURL   string  `json:"avatar_url"`
		}
		data, status, err := a.doJSON(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/_matrix/client/v3/profile/"+url.PathEscape(id), nil, "", &doc)
		if err != nil {
			lastErr = err
			continue
		}
		if status == http.StatusNotFound || status == http.StatusBadRequest {
			lastErr = fmt.Errorf("%w: Matrix user %s not found", adapter.ErrNotFound, id)
			continue
		}
		if status < 200 || status >= 300 {
			lastErr = fmt.Errorf("matrix: profile status %d: %s", status, strings.TrimSpace(string(data)))
			continue
		}
		display := ""
		if doc.DisplayName != nil {
			display = strings.TrimSpace(*doc.DisplayName)
		}
		handle := id
		if !strings.HasPrefix(handle, "@") {
			handle = "@" + handle
		}
		instance := ""
		if idx := strings.Index(handle, ":"); idx >= 0 {
			instance = handle[idx+1:]
		}
		return &adapter.RemoteProfile{
			Protocol: model.ProtocolMatrix, ID: id, Handle: handle,
			DisplayName: display, AvatarURL: a.mediaURL(base, doc.AvatarURL),
			Instance: instance, Raw: data,
		}, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: Matrix user %s", adapter.ErrNotFound, id)
}

// MapRoomEvent maps a Matrix room message event to a RemotePost.
func (a *Adapter) MapRoomEvent(ctx context.Context, baseURL string, room Room, ev RoomEvent) (*adapter.RemotePost, error) {
	var content messageContent
	if err := json.Unmarshal(ev.Content, &content); err != nil {
		return nil, fmt.Errorf("%w: malformed Matrix event content", adapter.ErrNotFound)
	}
	switch content.MsgType {
	case "m.text", "m.notice", "m.emote", "m.image", "m.file", "m.video", "m.audio", "":
	default:
		return nil, fmt.Errorf("%w: unsupported Matrix message type %s", adapter.ErrNotFound, content.MsgType)
	}
	body := strings.TrimSpace(content.Body)
	if content.MsgType == "m.emote" && body != "" {
		body = "* " + ev.Sender + " " + body
	}
	var attachments []model.Attachment
	if content.URL != "" {
		mediaType := ""
		if content.Info != nil {
			mediaType = content.Info.Mimetype
		}
		if mediaType == "" {
			switch content.MsgType {
			case "m.image":
				mediaType = "image/*"
			case "m.video":
				mediaType = "video/*"
			case "m.audio":
				mediaType = "audio/*"
			}
		}
		description := content.Body
		if description == "" {
			description = content.Filename
		}
		attachments = append(attachments, model.Attachment{
			URL: a.mediaURL(baseURL, content.URL), MediaType: mediaType, Description: description,
		})
		if content.MsgType == "m.image" || content.MsgType == "m.file" || content.MsgType == "m.video" || content.MsgType == "m.audio" {
			if body == content.Filename || body == content.Body {
				body = ""
			}
		}
	}
	if body == "" && len(attachments) == 0 {
		return nil, fmt.Errorf("%w: empty Matrix message", adapter.ErrNotFound)
	}
	profile, err := a.FetchProfile(ctx, ev.Sender)
	if err != nil || profile == nil {
		profile = &adapter.RemoteProfile{
			Protocol: model.ProtocolMatrix, ID: ev.Sender, Handle: ev.Sender,
			DisplayName: ev.Sender, Instance: matrixUserServer(ev.Sender),
		}
	} else {
		cp := *profile
		profile = &cp
	}
	roomID := ev.RoomID
	if roomID == "" {
		roomID = room.ID
	}
	inReplyTo := ""
	if content.RelatesTo != nil && content.RelatesTo.InReplyTo != nil && content.RelatesTo.InReplyTo.EventID != "" {
		inReplyTo = roomID + "/" + content.RelatesTo.InReplyTo.EventID
	}
	var mentions []string
	if content.Mentions != nil {
		mentions = append(mentions, content.Mentions.UserIDs...)
	}
	createdAt := a.now()
	if ev.OriginServerTS > 0 {
		createdAt = time.UnixMilli(ev.OriginServerTS).UTC()
	}
	raw, _ := json.Marshal(ev)
	return &adapter.RemotePost{
		Protocol: model.ProtocolMatrix, ObjectID: roomID + "/" + ev.EventID,
		Author: *profile, Content: body, Visibility: model.VisibilityPublic,
		CreatedAt: createdAt, InReplyTo: inReplyTo, Attachments: attachments,
		Mentions: mentions, SignatureReference: ev.EventID, Raw: raw,
	}, nil
}

func matrixUserServer(userID string) string {
	if idx := strings.Index(userID, ":"); idx >= 0 {
		return userID[idx+1:]
	}
	return ""
}

// FetchPost fetches a Matrix event by "roomID/eventID" object ID.
func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	idx := strings.Index(objectID, "/")
	if idx <= 0 || idx == len(objectID)-1 {
		return nil, fmt.Errorf("%w: Matrix object ID must be roomID/eventID", adapter.ErrNotFound)
	}
	roomID, eventID := objectID[:idx], objectID[idx+1:]
	var lastErr error
	for _, base := range a.BaseURLs() {
		events, err := a.RoomMessages(ctx, base, roomID, 50)
		if err != nil {
			lastErr = err
			continue
		}
		for _, ev := range events {
			if ev.EventID == eventID {
				return a.MapRoomEvent(ctx, base, Room{ID: roomID}, ev)
			}
		}
		lastErr = fmt.Errorf("%w: Matrix event %s not found", adapter.ErrNotFound, objectID)
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: Matrix event %s", adapter.ErrNotFound, objectID)
}

func unsupported(op string) error {
	return &adapter.CapabilityError{
		Protocol: model.ProtocolMatrix,
		Reason:   fmt.Sprintf("Matrix %s is not supported in the read-only adapter", op),
	}
}

func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("publish")
}
func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("follow")
}
func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("like")
}
func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("react")
}
func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("repost")
}
func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, unsupported("delete")
}
