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
	"sync"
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

const defaultDirectoryURL = "https://plc.directory"

// Adapter implements adapter.Adapter for AT Protocol.
type Adapter struct {
	client       *http.Client
	baseURLs     []string
	directoryURL string
	userAgent    string
	now          func() time.Time

	mu       sync.RWMutex
	sessions map[string]*pdsSession // local accountID -> PDS session

	oauthMu    sync.Mutex
	oauthFlows map[string]*oauthFlow

	persistMu       sync.RWMutex
	persistence     SessionPersistence
	persistSessions bool

	mediaMu          sync.RWMutex
	attachmentLoader AttachmentLoader
}

var _ adapter.Adapter = (*Adapter)(nil)
var _ adapter.ProofVerifier = (*Adapter)(nil)

// New returns an AT Protocol adapter pointed at the public AppView.
func New() *Adapter {
	return NewWithOptions(nil, defaultBaseURL)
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
		client:       client,
		baseURLs:     []string{strings.TrimRight(baseURL, "/")},
		directoryURL: defaultDirectoryURL,
		userAgent:    defaultUserAgent,
		now:          time.Now,
		sessions:     make(map[string]*pdsSession),
		oauthFlows:   make(map[string]*oauthFlow),
	}
}

// SetBaseURLs replaces the AppView/relay base URLs used for public reads.
// Multiple URLs are tried in order until one succeeds; an empty list falls
// back to the public AppView.
func (a *Adapter) SetBaseURLs(urls []string) {
	seen := make(map[string]bool, len(urls))
	cleaned := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		cleaned = append(cleaned, u)
	}
	if len(cleaned) == 0 {
		cleaned = []string{defaultBaseURL}
	}
	a.mu.Lock()
	a.baseURLs = cleaned
	a.mu.Unlock()
}

// BaseURLs returns the configured read base URLs.
func (a *Adapter) BaseURLs() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := append([]string(nil), a.baseURLs...)
	if len(out) == 0 {
		out = []string{defaultBaseURL}
	}
	return out
}

// getXRPC performs a GET request against each configured base URL until one
// succeeds.
func (a *Adapter) getXRPC(ctx context.Context, path string) ([]byte, error) {
	var lastErr error
	for _, base := range a.BaseURLs() {
		body, err := a.get(ctx, base+path)
		if err == nil {
			return body, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w: no AT Protocol base URLs configured", adapter.ErrNotFound)
	}
	return nil, lastErr
}

// doJSONAnyBase performs a JSON request against each configured base URL until
// one returns a 2xx response.
func (a *Adapter) doJSONAnyBase(ctx context.Context, method, path string, body any, bearer string) (int, []byte, error) {
	var lastStatus int
	var lastData []byte
	var lastErr error
	for _, base := range a.BaseURLs() {
		status, data, err := a.doJSON(ctx, method, base+path, body, bearer)
		if err != nil {
			lastErr = err
			continue
		}
		if status >= 200 && status < 300 {
			return status, data, nil
		}
		lastStatus, lastData = status, data
	}
	if lastStatus == 0 && lastErr != nil {
		return 0, nil, lastErr
	}
	return lastStatus, lastData, nil
}

// SetDirectoryURL overrides the DID directory base URL (PLC directory) for
// tests or self-hosted resolvers.
func (a *Adapter) SetDirectoryURL(u string) {
	if u != "" {
		a.directoryURL = strings.TrimRight(u, "/")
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
			adapter.CapQuote:         "Quote posts use app.bsky.embed.record (or recordWithMedia with images) for AT Protocol posts.",
			adapter.CapEdit:          "Records can be replaced, but there is no edit history.",
			adapter.CapPublish:       "Repository writes use a PDS session created with Bluesky OAuth or an app password; images use com.atproto.repo.uploadBlob.",
			adapter.CapReply:         "Replies are app.bsky.feed.post records with reply root/parent refs.",
			adapter.CapFollow:        "Follows are app.bsky.graph.follow records.",
			adapter.CapLike:          "Likes are app.bsky.feed.like records.",
			adapter.CapRepost:        "Reposts are app.bsky.feed.repost records.",
			adapter.CapDelete:        "Deletes call com.atproto.repo.deleteRecord.",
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
	raw, err := a.getXRPC(ctx, "/xrpc/app.bsky.actor.getProfile?actor="+url.QueryEscape(actor))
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
	raw, err := a.getXRPC(ctx, "/xrpc/app.bsky.feed.getPosts?uris="+url.QueryEscape(objectID))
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
				Facets []struct {
					Features []struct {
						Type string `json:"$type"`
						Tag  string `json:"tag"`
						DID  string `json:"did"`
					} `json:"features"`
				} `json:"facets"`
				Embed *struct {
					Record struct {
						URI string `json:"uri"`
					} `json:"record"`
				} `json:"embed"`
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
	var tags []model.Tag
	var mentions []string
	for _, facet := range p.Record.Facets {
		for _, feat := range facet.Features {
			switch feat.Type {
			case "app.bsky.richtext.facet#tag":
				if feat.Tag != "" {
					tags = append(tags, model.Tag{Type: "hashtag", Name: "#" + feat.Tag})
				}
			case "app.bsky.richtext.facet#mention":
				if feat.DID != "" {
					mentions = append(mentions, feat.DID)
				}
			}
		}
	}
	quoted := ""
	if p.Record.Embed != nil {
		quoted = p.Record.Embed.Record.URI
	}
	return &adapter.RemotePost{
		Protocol:           model.ProtocolATProto,
		ObjectID:           p.URI,
		Content:            p.Record.Text,
		Visibility:         model.VisibilityPublic,
		CreatedAt:          createdAt,
		InReplyTo:          inReplyTo,
		QuotedPostID:       quoted,
		Tags:               tags,
		Mentions:           mentions,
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
