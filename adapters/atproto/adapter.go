// Package atproto implements the KNOTIA adapter for AT Protocol.
//
// v0.1 supports read operations against the public AppView (profile and post
// fetch). Repository writes require OAuth / PDS sessions and are planned for
// v0.5 (see specifications/interoperability/atproto.md).
package atproto

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	defaultBaseURL   = "https://public.api.bsky.app"
	defaultUserAgent = "KNOTIA/0.1 (+https://github.com/knotia-project/knotia)"
	defaultTimeout   = 10 * time.Second
	maxResponseBytes = 2 << 20
)

// Adapter implements adapter.Adapter for AT Protocol.
type Adapter struct {
	client    *http.Client
	baseURL   string
	userAgent string
}

var _ adapter.Adapter = (*Adapter)(nil)

// New returns an AT Protocol adapter pointed at the public AppView.
func New() *Adapter {
	return &Adapter{
		client:    &http.Client{Timeout: defaultTimeout},
		baseURL:   defaultBaseURL,
		userAgent: defaultUserAgent,
	}
}

// NewWithOptions returns an adapter with a custom client and AppView base URL
// (used by tests and self-hosted AppViews).
func NewWithOptions(client *http.Client, baseURL string) *Adapter {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &Adapter{
		client:    client,
		baseURL:   strings.TrimRight(baseURL, "/"),
		userAgent: defaultUserAgent,
	}
}

// Protocol returns the AT Protocol identifier.
func (a *Adapter) Protocol() model.Protocol { return model.ProtocolATProto }

// Capabilities declares AT Protocol target support and its limitations.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolATProto,
		DisplayName: "AT Protocol",
		Supports: map[adapter.Capability]adapter.SupportLevel{
			adapter.CapFetchProfile:  adapter.SupportFull,
			adapter.CapFetchPost:     adapter.SupportFull,
			adapter.CapPublish:       adapter.SupportFull,
			adapter.CapReply:         adapter.SupportFull,
			adapter.CapFollow:        adapter.SupportFull,
			adapter.CapLike:          adapter.SupportFull,
			adapter.CapEmojiReaction: adapter.SupportUnsupported,
			adapter.CapRepost:        adapter.SupportFull,
			adapter.CapQuote:         adapter.SupportPartial,
			adapter.CapEdit:          adapter.SupportPartial,
			adapter.CapDelete:        adapter.SupportFull,
			adapter.CapPoll:          adapter.SupportUnsupported,
			adapter.CapSearch:        adapter.SupportPartial,
		},
		Visibilities: []model.Visibility{model.VisibilityPublic},
		Notes: map[adapter.Capability]string{
			adapter.CapEmojiReaction: "AT Protocol has no native emoji reactions.",
			adapter.CapQuote:         "Quote posts are represented with embed records; client support varies.",
			adapter.CapEdit:          "Records can be replaced, but there is no edit history.",
			adapter.CapPublish:       "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapReply:         "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapFollow:        "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapLike:          "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapRepost:        "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapDelete:        "Repository writes require OAuth/PDS session; not yet implemented in this build (v0.5).",
			adapter.CapFetchProfile:  "Reads use the public AppView.",
			adapter.CapFetchPost:     "Reads use the public AppView.",
		},
	}, nil
}

// FetchProfile resolves an AT Protocol actor (DID or handle) via the AppView.
func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	actor := strings.TrimPrefix(strings.TrimSpace(identifier), "@")
	if actor == "" {
		return nil, fmt.Errorf("%w: empty AT Protocol identifier", adapter.ErrNotFound)
	}
	endpoint := a.baseURL + "/xrpc/app.bsky.actor.getProfile?actor=" + url.QueryEscape(actor)
	raw, err := a.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var doc struct {
		DID         string `json:"did"`
		Handle      string `json:"handle"`
		DisplayName string `json:"displayName"`
		Description string `json:"description"`
		Avatar      string `json:"avatar"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("atproto: decode profile: %w", err)
	}
	if doc.DID == "" {
		return nil, fmt.Errorf("%w: profile has no DID", adapter.ErrNotFound)
	}
	return &adapter.RemoteProfile{
		Protocol:    model.ProtocolATProto,
		ID:          doc.DID,
		Handle:      doc.Handle,
		DisplayName: doc.DisplayName,
		Bio:         doc.Description,
		AvatarURL:   doc.Avatar,
		Instance:    "bsky.app",
		Raw:         raw,
	}, nil
}

// FetchPost fetches an AT Protocol post (at:// URI) via the AppView.
func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	endpoint := a.baseURL + "/xrpc/app.bsky.feed.getPosts?uris=" + url.QueryEscape(objectID)
	raw, err := a.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Posts []struct {
			URI    string `json:"uri"`
			CID    string `json:"cid"`
			Author struct {
				DID         string `json:"did"`
				Handle      string `json:"handle"`
				DisplayName string `json:"displayName"`
				Avatar      string `json:"avatar"`
			} `json:"author"`
			Record struct {
				Type      string `json:"$type"`
				Text      string `json:"text"`
				CreatedAt string `json:"createdAt"`
				Reply     *struct {
					Parent struct {
						URI string `json:"uri"`
					} `json:"parent"`
				} `json:"reply"`
			} `json:"record"`
		} `json:"posts"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("atproto: decode post: %w", err)
	}
	if len(doc.Posts) == 0 {
		return nil, fmt.Errorf("%w: %s", adapter.ErrNotFound, objectID)
	}
	p := doc.Posts[0]
	var createdAt time.Time
	if p.Record.CreatedAt != "" {
		if t, err := time.Parse(time.RFC3339, p.Record.CreatedAt); err == nil {
			createdAt = t
		}
	}
	inReplyTo := ""
	if p.Record.Reply != nil {
		inReplyTo = p.Record.Reply.Parent.URI
	}
	return &adapter.RemotePost{
		Protocol:           model.ProtocolATProto,
		ObjectID:           p.URI,
		Content:            p.Record.Text,
		Visibility:         model.VisibilityPublic,
		CreatedAt:          createdAt,
		InReplyTo:          inReplyTo,
		SignatureReference: p.CID,
		Author: adapter.RemoteProfile{
			Protocol:    model.ProtocolATProto,
			ID:          p.Author.DID,
			Handle:      p.Author.Handle,
			DisplayName: p.Author.DisplayName,
			AvatarURL:   p.Author.Avatar,
			Instance:    "bsky.app",
		},
		Raw: raw,
	}, nil
}

// --- Outbound operations (planned for v0.5) ---

// Publish is not implemented in v0.1.
func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol repository writes require OAuth/PDS session (planned for v0.5)", adapter.ErrNotImplemented)
}

// Follow is not implemented in v0.1.
func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol repository writes require OAuth/PDS session (planned for v0.5)", adapter.ErrNotImplemented)
}

// Like is not implemented in v0.1.
func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol repository writes require OAuth/PDS session (planned for v0.5)", adapter.ErrNotImplemented)
}

// React is not implemented in v0.1.
func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol has no native emoji reactions (planned for v0.5)", adapter.ErrNotImplemented)
}

// Repost is not implemented in v0.1.
func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol repository writes require OAuth/PDS session (planned for v0.5)", adapter.ErrNotImplemented)
}

// Delete is not implemented in v0.1.
func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: AT Protocol repository writes require OAuth/PDS session (planned for v0.5)", adapter.ErrNotImplemented)
}

func (a *Adapter) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("atproto: invalid URL: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", a.userAgent)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("atproto: GET %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return nil, fmt.Errorf("%w: %s", adapter.ErrNotFound, endpoint)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("atproto: GET %s: status %d", endpoint, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("atproto: read response: %w", err)
	}
	return body, nil
}
