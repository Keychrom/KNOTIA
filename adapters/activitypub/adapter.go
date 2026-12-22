// Package activitypub implements the KNOTIA adapter for ActivityPub.
//
// v0.1 supports read operations (WebFinger discovery, actor and object fetch)
// against public servers. Outbound delivery requires HTTP Signatures and is
// planned for v0.2 (see specifications/interoperability/activitypub.md).
package activitypub

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	defaultUserAgent  = "KNOTIA/0.1 (+https://github.com/knotia-project/knotia)"
	defaultTimeout    = 10 * time.Second
	maxResponseBytes  = 2 << 20 // 2 MiB
	activityStreamsNS = "https://www.w3.org/ns/activitystreams"
	publicCollection  = activityStreamsNS + "#Public"
	acceptActivity    = `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`
)

// Adapter implements adapter.Adapter for ActivityPub.
type Adapter struct {
	client    *http.Client
	userAgent string
}

var _ adapter.Adapter = (*Adapter)(nil)

// New returns an ActivityPub adapter with a default HTTP client.
func New() *Adapter {
	return &Adapter{
		client:    &http.Client{Timeout: defaultTimeout},
		userAgent: defaultUserAgent,
	}
}

// NewWithClient returns an ActivityPub adapter using a custom HTTP client
// (useful for tests and proxies).
func NewWithClient(client *http.Client) *Adapter {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &Adapter{client: client, userAgent: defaultUserAgent}
}

// Protocol returns the ActivityPub protocol identifier.
func (a *Adapter) Protocol() model.Protocol { return model.ProtocolActivityPub }

// Capabilities declares ActivityPub support and its limitations.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolActivityPub,
		DisplayName: "ActivityPub",
		Supports: map[adapter.Capability]adapter.SupportLevel{
			adapter.CapFetchProfile:  adapter.SupportFull,
			adapter.CapFetchPost:     adapter.SupportFull,
			adapter.CapPublish:       adapter.SupportFull,
			adapter.CapReply:         adapter.SupportFull,
			adapter.CapFollow:        adapter.SupportFull,
			adapter.CapLike:          adapter.SupportFull,
			adapter.CapEmojiReaction: adapter.SupportPartial,
			adapter.CapRepost:        adapter.SupportFull,
			adapter.CapQuote:         adapter.SupportPartial,
			adapter.CapEdit:          adapter.SupportPartial,
			adapter.CapDelete:        adapter.SupportPartial,
			adapter.CapPoll:          adapter.SupportPartial,
			adapter.CapSearch:        adapter.SupportUnsupported,
		},
		Visibilities: []model.Visibility{
			model.VisibilityPublic,
			model.VisibilityUnlisted,
			model.VisibilityFollowers,
			model.VisibilityMentioned,
		},
		Notes: map[adapter.Capability]string{
			adapter.CapEmojiReaction: "EmojiReact is a de-facto extension; servers without it may only receive a Like.",
			adapter.CapQuote:         "Quote posts are not standardized across fediverse servers.",
			adapter.CapEdit:          "Edit propagation depends on server support (Update activities).",
			adapter.CapDelete:        "Deletion propagation is not guaranteed by all servers.",
			adapter.CapPoll:          "Poll support depends on the remote server.",
			adapter.CapPublish:       "Outbound delivery requires HTTP Signatures; not yet implemented in this build (v0.2).",
			adapter.CapReply:         "Outbound delivery requires HTTP Signatures; not yet implemented in this build (v0.2).",
			adapter.CapFollow:        "Outbound delivery requires HTTP Signatures; not yet implemented in this build (v0.2).",
			adapter.CapLike:          "Outbound delivery requires HTTP Signatures; not yet implemented in this build (v0.2).",
			adapter.CapRepost:        "Outbound delivery requires HTTP Signatures; not yet implemented in this build (v0.2).",
		},
	}, nil
}

// FetchProfile resolves an ActivityPub actor. It accepts @user@host, acct: URIs
// and actor URLs, using WebFinger for handle discovery.
func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	actorURL := ""
	handle := ""
	instance := ""

	if strings.HasPrefix(identifier, "http://") || strings.HasPrefix(identifier, "https://") {
		actorURL = identifier
		if u, err := url.Parse(identifier); err == nil {
			instance = strings.ToLower(u.Hostname())
		}
	} else {
		user, host, err := splitHandle(identifier)
		if err != nil {
			return nil, err
		}
		handle = "@" + user + "@" + host
		instance = host
		actorURL, err = a.webfinger(ctx, user, host)
		if err != nil {
			return nil, err
		}
	}

	raw, err := a.get(ctx, actorURL, acceptActivity)
	if err != nil {
		return nil, err
	}
	var doc struct {
		ID                string          `json:"id"`
		PreferredUsername string          `json:"preferredUsername"`
		Name              string          `json:"name"`
		Summary           string          `json:"summary"`
		Icon              json.RawMessage `json:"icon"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("activitypub: decode actor %s: %w", actorURL, err)
	}
	if doc.ID == "" {
		doc.ID = actorURL
	}
	if handle == "" && doc.PreferredUsername != "" {
		domain := instance
		if u, err := url.Parse(doc.ID); err == nil && u.Hostname() != "" {
			domain = strings.ToLower(u.Hostname())
		}
		if domain != "" {
			handle = "@" + doc.PreferredUsername + "@" + domain
		}
	}
	display := doc.Name
	if display == "" {
		display = doc.PreferredUsername
	}
	return &adapter.RemoteProfile{
		Protocol:    model.ProtocolActivityPub,
		ID:          doc.ID,
		Handle:      handle,
		DisplayName: display,
		Bio:         stripHTML(doc.Summary),
		AvatarURL:   parseIconURL(doc.Icon),
		Instance:    instance,
		Raw:         raw,
	}, nil
}

// FetchPost fetches an ActivityPub object (Note, Article, ...).
func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	raw, err := a.get(ctx, objectID, acceptActivity)
	if err != nil {
		return nil, err
	}
	var doc struct {
		ID           string          `json:"id"`
		AttributedTo json.RawMessage `json:"attributedTo"`
		Content      string          `json:"content"`
		Summary      string          `json:"summary"`
		Published    string          `json:"published"`
		InReplyTo    json.RawMessage `json:"inReplyTo"`
		To           []string        `json:"to"`
		CC           []string        `json:"cc"`
		Attachment   []struct {
			URL       string `json:"url"`
			MediaType string `json:"mediaType"`
			Name      string `json:"name"`
		} `json:"attachment"`
		Tag []struct {
			Type string `json:"type"`
			Name string `json:"name"`
			Href string `json:"href"`
		} `json:"tag"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("activitypub: decode object %s: %w", objectID, err)
	}
	if doc.ID == "" {
		doc.ID = objectID
	}
	authorID := parseID(doc.AttributedTo)
	instance := ""
	if u, err := url.Parse(authorID); err == nil {
		instance = strings.ToLower(u.Hostname())
	}

	visibility := model.VisibilityUnlisted
	if containsString(doc.To, publicCollection) {
		visibility = model.VisibilityPublic
	} else if containsString(doc.CC, publicCollection) {
		visibility = model.VisibilityUnlisted
	}

	var createdAt time.Time
	if doc.Published != "" {
		if t, err := time.Parse(time.RFC3339, doc.Published); err == nil {
			createdAt = t
		}
	}

	attachments := make([]model.Attachment, 0, len(doc.Attachment))
	for _, att := range doc.Attachment {
		urlStr := att.URL
		if urlStr == "" {
			continue
		}
		attachments = append(attachments, model.Attachment{
			URL:         urlStr,
			MediaType:   att.MediaType,
			Description: att.Name,
		})
	}
	tags := make([]model.Tag, 0, len(doc.Tag))
	for _, tag := range doc.Tag {
		if strings.EqualFold(tag.Type, "Hashtag") || strings.EqualFold(tag.Type, "Mention") {
			tags = append(tags, model.Tag{Type: strings.ToLower(tag.Type), Name: tag.Name, Href: tag.Href})
		}
	}

	return &adapter.RemotePost{
		Protocol:           model.ProtocolActivityPub,
		ObjectID:           doc.ID,
		Content:            stripHTML(doc.Content),
		ContentWarning:     doc.Summary,
		Visibility:         visibility,
		CreatedAt:          createdAt,
		InReplyTo:          parseID(doc.InReplyTo),
		Attachments:        attachments,
		Tags:               tags,
		SignatureReference: "http-signature",
		Author: adapter.RemoteProfile{
			Protocol: model.ProtocolActivityPub,
			ID:       authorID,
			Instance: instance,
		},
		Raw: raw,
	}, nil
}

// --- Outbound operations (planned for v0.2) ---

// Publish is not implemented in v0.1.
func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// Follow is not implemented in v0.1.
func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// Like is not implemented in v0.1.
func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// React is not implemented in v0.1.
func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// Repost is not implemented in v0.1.
func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// Delete is not implemented in v0.1.
func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, fmt.Errorf("%w: ActivityPub delivery requires HTTP Signatures (planned for v0.2)", adapter.ErrNotImplemented)
}

// --- Helpers ---

func (a *Adapter) get(ctx context.Context, target, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("activitypub: invalid URL %q: %w", target, err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", a.userAgent)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("activitypub: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", adapter.ErrNotFound, target)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("activitypub: GET %s: status %d", target, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("activitypub: read %s: %w", target, err)
	}
	return body, nil
}

func (a *Adapter) webfinger(ctx context.Context, user, host string) (string, error) {
	resource := url.QueryEscape("acct:" + user + "@" + host)
	target := "https://" + host + "/.well-known/webfinger?resource=" + resource
	raw, err := a.get(ctx, target, "application/jrd+json, application/json")
	if err != nil {
		return "", err
	}
	var doc struct {
		Links []struct {
			Rel  string `json:"rel"`
			Type string `json:"type"`
			Href string `json:"href"`
		} `json:"links"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("activitypub: decode webfinger for %s@%s: %w", user, host, err)
	}
	for _, l := range doc.Links {
		if l.Rel == "self" && l.Href != "" {
			if strings.Contains(l.Type, "activity+json") || strings.Contains(l.Type, "activitystreams") {
				return l.Href, nil
			}
		}
	}
	for _, l := range doc.Links {
		if l.Rel == "self" && l.Href != "" {
			return l.Href, nil
		}
	}
	return "", fmt.Errorf("%w: no ActivityPub actor link in WebFinger for %s@%s", adapter.ErrNotFound, user, host)
}

func splitHandle(identifier string) (user, host string, err error) {
	s := strings.TrimSpace(identifier)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "acct:"), "acct:")
	s = strings.TrimPrefix(s, "@")
	parts := strings.Split(s, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("activitypub: malformed handle %q", identifier)
	}
	return parts[0], strings.ToLower(parts[1]), nil
}

func parseIconURL(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.URL
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return parseIconURL(arr[0])
	}
	return ""
}

// parseID extracts an IRI from a JSON value that may be a string, an object
// with an "id" field, or an array of either.
func parseID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.ID != "" {
		return obj.ID
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		return parseID(arr[0])
	}
	return ""
}

var htmlTag = regexp.MustCompile(`(?is)<[^>]+>`)

// stripHTML converts ActivityStreams HTML content into plain text.
func stripHTML(s string) string {
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n", "</div>", "\n", "</li>", "\n",
	)
	s = replacer.Replace(s)
	s = htmlTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
