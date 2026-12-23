// Package concrnt implements a read-only KNOTIA adapter for the Concrnt
// protocol (https://square.concrnt.net/protocol/): server discovery, entity and
// document resolution, profile fetch, post mapping and public community
// timeline reads. Concrnt writes require client-held secp256k1 identity keys
// and are intentionally out of scope for this adapter.
package concrnt

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	// DefaultServerURL is the official Concrnt server used by concrnt.world
	// when no admin-configured Concrnt server is present.
	DefaultServerURL = "https://ariake.concrnt.net"
	defaultTimeout   = 15 * time.Second
	maxResponseBytes = 4 << 20
	userAgent        = "KNOTIA/0.8 (+Concrnt reader)"
	serverCacheTTL   = 10 * time.Minute
	entityCacheTTL   = 10 * time.Minute
	profileCacheTTL  = 10 * time.Minute

	schemaCommunityTimeline   = "https://schema.concrnt.world/t/community.json"
	schemaLikeAssociation     = "https://schema.concrnt.world/a/like.json"
	schemaReactionAssociation = "https://schema.concrnt.world/a/reaction.json"
)

var (
	_              adapter.Adapter = (*Adapter)(nil)
	hashtagPattern                 = regexp.MustCompile(`#([\p{L}\p{N}_]{1,50})`)
)

type serverInfo struct {
	Version   string            `json:"version"`
	Domain    string            `json:"domain"`
	CSID      string            `json:"csid"`
	Layer     string            `json:"layer"`
	Endpoints map[string]string `json:"endpoints"`
	fetchedAt time.Time
}

type entityValue struct {
	Domain string `json:"domain"`
	Alias  string `json:"alias"`
}

type profileValue struct {
	Username    string `json:"username"`
	Description string `json:"description"`
	Avatar      string `json:"avatar"`
	Banner      string `json:"banner"`
}

type signedDocument struct {
	CCKV     string          `json:"cckv"`
	CCFS     string          `json:"ccfs"`
	Document string          `json:"document"`
	Proof    json.RawMessage `json:"proof"`
}

type proofInfo struct {
	Type      string `json:"type"`
	Signature string `json:"signature"`
	Key       string `json:"key"`
	Href      string `json:"href"`
}

type concrntDocument struct {
	Kind        string          `json:"kind"`
	Key         string          `json:"key"`
	Schema      string          `json:"schema"`
	Value       json.RawMessage `json:"value"`
	Author      string          `json:"author"`
	CreatedAt   time.Time       `json:"createdAt"`
	Distributes []string        `json:"distributes,omitempty"`
	Associate   string          `json:"associate,omitempty"`
}

type messageValue struct {
	Body      string `json:"body"`
	TargetURI string `json:"targetURI"`
	Medias    []struct {
		MediaURL     string `json:"mediaURL"`
		MediaType    string `json:"mediaType"`
		ThumbnailURL string `json:"thumbnailURL"`
		AltText      string `json:"altText"`
	} `json:"medias"`
	ProfileOverride *struct {
		Username string `json:"username"`
		Avatar   string `json:"avatar"`
	} `json:"profileOverride"`
}

type resolvedDocument struct {
	SD  signedDocument
	Doc concrntDocument
	Raw []byte
}

// Community is a public Concrnt community timeline discovered on a server.
type Community struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Shortname   string `json:"shortname,omitempty"`
	Description string `json:"description,omitempty"`
	Banner      string `json:"banner,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Server      string `json:"server,omitempty"`
}

// TimelineEntry is an item returned by net.concrnt.world.timeline.recent.
type TimelineEntry struct {
	Href      string    `json:"href"`
	Timestamp time.Time `json:"timestamp"`
	Source    string    `json:"source"`
}

// Association is a Concrnt association document (like or emoji reaction)
// targeting a message. KNOTIA displays these as reactions on ingested posts.
type Association struct {
	CCFS        string    `json:"ccfs,omitempty"`
	Author      string    `json:"author"`
	Handle      string    `json:"handle,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	Instance    string    `json:"instance,omitempty"`
	Schema      string    `json:"schema"`
	Target      string    `json:"associate"`
	Shortcode   string    `json:"shortcode,omitempty"`
	ImageURL    string    `json:"image_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Adapter implements read-only Concrnt federation.
type Adapter struct {
	mu       sync.RWMutex
	baseURLs []string
	client   *http.Client
	now      func() time.Time

	cacheMu     sync.RWMutex
	servers     map[string]serverCacheEntry
	domains     map[string]domainCacheEntry
	communities map[string]communityCacheEntry
}

type communityCacheEntry struct {
	info      model.CommunityInfo
	fetchedAt time.Time
}

type serverCacheEntry struct {
	info      serverInfo
	fetchedAt time.Time
}

type domainCacheEntry struct {
	domain    string
	alias     string
	fetchedAt time.Time
}

type profileCacheEntry struct {
	profile   *adapter.RemoteProfile
	fetchedAt time.Time
}

// New returns a Concrnt adapter pointed at the default public server.
func New() *Adapter { return NewWithOptions(nil, "") }

// NewWithOptions creates an adapter with a custom client and default server.
func NewWithOptions(client *http.Client, serverURL string) *Adapter {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	if strings.TrimSpace(serverURL) == "" {
		serverURL = DefaultServerURL
	}
	a := &Adapter{
		client:      client,
		now:         time.Now,
		servers:     make(map[string]serverCacheEntry),
		domains:     make(map[string]domainCacheEntry),
		communities: make(map[string]communityCacheEntry),
	}
	a.baseURLs = normalizeServers([]string{serverURL})
	return a
}

// NewWithBases creates an adapter with explicit servers and a custom client.
func NewWithBases(client *http.Client, servers []string) *Adapter {
	a := NewWithOptions(client, "")
	a.SetBaseURLs(servers)
	return a
}

// Protocol returns the Concrnt protocol identifier.
func (a *Adapter) Protocol() model.Protocol { return model.ProtocolConcrnt }

// Capabilities declares Concrnt read support and its limitations.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolConcrnt,
		DisplayName: "Concrnt",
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
			adapter.CapFetchProfile: "Reads Concrnt entity and profile documents (cckv://) from the user's home server.",
			adapter.CapFetchPost:    "Reads signed Concrnt message documents (plaintext, markdown, gfm, mfm, media, reply, reroute).",
			adapter.CapPublish:      "Concrnt writes are signed with client-held secp256k1 identity keys; this adapter is read-only.",
		},
	}, nil
}

func normalizeServers(urls []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) == 0 {
		out = []string{DefaultServerURL}
	}
	return out
}

// SetBaseURLs replaces the configured Concrnt server base URLs. An empty list
// falls back to the default public server.
func (a *Adapter) SetBaseURLs(urls []string) {
	a.mu.Lock()
	a.baseURLs = normalizeServers(urls)
	a.cacheMu.Lock()
	a.servers = make(map[string]serverCacheEntry)
	a.cacheMu.Unlock()
	a.mu.Unlock()
}

// BaseURLs returns a copy of the configured Concrnt server base URLs.
func (a *Adapter) BaseURLs() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]string(nil), a.baseURLs...)
}

func (a *Adapter) getJSON(ctx context.Context, endpoint string, out any) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("concrnt: invalid URL: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("concrnt: GET %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return nil, fmt.Errorf("%w: %s", adapter.ErrNotFound, endpoint)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("concrnt: GET %s: status %d", endpoint, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("concrnt: read response: %w", err)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("concrnt: decode response: %w", err)
		}
	}
	return data, nil
}

func (a *Adapter) getServer(ctx context.Context, baseURL string) (*serverInfo, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("concrnt: empty server URL")
	}
	now := a.now()
	a.cacheMu.RLock()
	entry, ok := a.servers[baseURL]
	a.cacheMu.RUnlock()
	if ok && now.Sub(entry.fetchedAt) < serverCacheTTL {
		info := entry.info
		return &info, nil
	}
	var info serverInfo
	if _, err := a.getJSON(ctx, baseURL+"/.well-known/concrnt", &info); err != nil {
		return nil, err
	}
	if info.Domain == "" || !strings.HasPrefix(info.Version, "2") {
		return nil, fmt.Errorf("concrnt: %s does not advertise a Concrnt v2 server document", baseURL)
	}
	info.fetchedAt = now
	a.cacheMu.Lock()
	a.servers[baseURL] = serverCacheEntry{info: info, fetchedAt: now}
	a.cacheMu.Unlock()
	return &info, nil
}

func expandTemplate(tmpl string, args map[string]string) string {
	if idx := strings.Index(tmpl, "{?"); idx >= 0 {
		path := tmpl[:idx]
		rest := tmpl[idx+2:]
		end := strings.IndexByte(rest, '}')
		if end >= 0 {
			names := strings.Split(rest[:end], ",")
			q := url.Values{}
			for _, name := range names {
				name = strings.TrimSpace(name)
				if v := args[name]; v != "" {
					q.Set(name, v)
				}
			}
			if encoded := q.Encode(); encoded != "" {
				return path + "?" + encoded
			}
			return path
		}
	}
	out := tmpl
	for k, v := range args {
		out = strings.ReplaceAll(out, "{"+k+"}", url.QueryEscape(v))
	}
	return out
}

func endpointURL(baseURL string, server *serverInfo, endpointName string, args map[string]string) (string, error) {
	tmpl, ok := server.Endpoints[endpointName]
	if !ok || strings.TrimSpace(tmpl) == "" {
		return "", fmt.Errorf("concrnt: server %s does not advertise %s", server.Domain, endpointName)
	}
	expanded := expandTemplate(tmpl, args)
	base, err := url.Parse(strings.TrimRight(baseURL, "/") + "/")
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(expanded)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func serverBaseForHost(host string) string {
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		return strings.TrimRight(host, "/")
	}
	lower := strings.ToLower(host)
	if strings.HasPrefix(lower, "localhost") || strings.HasPrefix(lower, "127.0.0.1") {
		return "http://" + host
	}
	return "https://" + host
}

func isCCID(owner string) bool {
	return strings.HasPrefix(strings.ToLower(owner), "con1")
}

func ownerOfURI(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return parsed.Host
}

func (a *Adapter) entityDomain(ctx context.Context, ccid string) (domain, alias string, err error) {
	now := a.now()
	a.cacheMu.RLock()
	entry, ok := a.domains[ccid]
	a.cacheMu.RUnlock()
	if ok && now.Sub(entry.fetchedAt) < entityCacheTTL {
		return entry.domain, entry.alias, nil
	}
	resolved, err := a.resolveDocument(ctx, "cckv://"+ccid, "")
	if err != nil {
		return "", "", err
	}
	var val entityValue
	if err := json.Unmarshal(resolved.Doc.Value, &val); err != nil || strings.TrimSpace(val.Domain) == "" {
		return "", "", fmt.Errorf("concrnt: entity %s has no domain", ccid)
	}
	val.Domain = strings.TrimSpace(val.Domain)
	val.Alias = strings.TrimSpace(val.Alias)
	a.cacheMu.Lock()
	a.domains[ccid] = domainCacheEntry{domain: val.Domain, alias: val.Alias, fetchedAt: now}
	a.cacheMu.Unlock()
	return val.Domain, val.Alias, nil
}

func (a *Adapter) resolveDocument(ctx context.Context, uri, hintBase string) (*resolvedDocument, error) {
	uri = strings.TrimSpace(uri)
	if !strings.HasPrefix(strings.ToLower(uri), "cckv://") && !strings.HasPrefix(strings.ToLower(uri), "ccfs://") {
		return nil, fmt.Errorf("%w: invalid Concrnt URI %q", adapter.ErrNotFound, uri)
	}
	owner := ownerOfURI(uri)
	if owner == "" {
		return nil, fmt.Errorf("%w: Concrnt URI has no owner", adapter.ErrNotFound)
	}
	candidates := make([]string, 0, 3)
	addCandidate := func(base string) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			return
		}
		for _, c := range candidates {
			if c == base {
				return
			}
		}
		candidates = append(candidates, base)
	}
	if hintBase != "" {
		addCandidate(hintBase)
	}
	if isCCID(owner) {
		now := a.now()
		a.cacheMu.RLock()
		entry, cached := a.domains[owner]
		a.cacheMu.RUnlock()
		if cached && now.Sub(entry.fetchedAt) < entityCacheTTL {
			addCandidate(serverBaseForHost(entry.domain))
		} else if !strings.EqualFold(strings.TrimRight(uri, "/"), "cckv://"+owner) {
			if domain, _, err := a.entityDomain(ctx, owner); err == nil {
				addCandidate(serverBaseForHost(domain))
			}
		}
	} else {
		addCandidate(serverBaseForHost(owner))
	}
	for _, base := range a.BaseURLs() {
		addCandidate(base)
	}
	var lastErr error
	for _, base := range candidates {
		server, err := a.getServer(ctx, base)
		if err != nil {
			lastErr = err
			continue
		}
		endpoint, err := endpointURL(base, server, "net.concrnt.core.resolve", map[string]string{"uri": uri})
		if err != nil {
			lastErr = err
			continue
		}
		var sd signedDocument
		raw, err := a.getJSON(ctx, endpoint, &sd)
		if err != nil {
			lastErr = err
			continue
		}
		if strings.TrimSpace(sd.Document) == "" {
			lastErr = fmt.Errorf("%w: signed document %s is empty", adapter.ErrNotFound, uri)
			continue
		}
		var doc concrntDocument
		if err := json.Unmarshal([]byte(sd.Document), &doc); err != nil {
			lastErr = fmt.Errorf("concrnt: decode document %s: %w", uri, err)
			continue
		}
		return &resolvedDocument{SD: sd, Doc: doc, Raw: raw}, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: %s", adapter.ErrNotFound, uri)
}

func (a *Adapter) profileFor(ctx context.Context, ccid string) (*adapter.RemoteProfile, error) {
	ccid = strings.TrimSpace(strings.TrimPrefix(ccid, "concrnt:"))
	if ccid == "" {
		return nil, fmt.Errorf("%w: empty Concrnt identifier", adapter.ErrNotFound)
	}
	domain, alias, err := a.entityDomain(ctx, ccid)
	instance := ""
	if err == nil {
		instance = domain
	}
	profileURI := "cckv://" + ccid + "/concrnt.world/profiles/main"
	hint := ""
	if domain != "" {
		hint = serverBaseForHost(domain)
	}
	resolved, err := a.resolveDocument(ctx, profileURI, hint)
	if err != nil {
		// A user may exist without a profile document; use the entity.
		if domain == "" {
			return nil, err
		}
		handle := "@" + ccid
		if alias != "" {
			handle = "@" + alias
		}
		return &adapter.RemoteProfile{
			Protocol: model.ProtocolConcrnt, ID: ccid, Handle: handle,
			DisplayName: ccid, Instance: domain,
		}, nil
	}
	var val profileValue
	_ = json.Unmarshal(resolved.Doc.Value, &val)
	username := strings.TrimSpace(val.Username)
	handle := "@" + ccid
	if alias != "" {
		handle = "@" + alias
	} else if username != "" && domain != "" {
		handle = "@" + username + "@" + domain
	}
	display := username
	if display == "" {
		display = alias
	}
	if display == "" {
		display = ccid
	}
	return &adapter.RemoteProfile{
		Protocol:    model.ProtocolConcrnt,
		ID:          ccid,
		Handle:      handle,
		DisplayName: display,
		Bio:         strings.TrimSpace(val.Description),
		AvatarURL:   strings.TrimSpace(val.Avatar),
		Instance:    instance,
		Raw:         resolved.Raw,
	}, nil
}

// FetchProfile resolves a Concrnt CCID (optionally with a "concrnt:" prefix)
// to a profile using the entity and profile documents.
func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(identifier), "concrnt:"))
	if id == "" {
		return nil, fmt.Errorf("%w: empty Concrnt identifier", adapter.ErrNotFound)
	}
	if strings.HasPrefix(strings.ToLower(id), "cckv://") {
		owner := ownerOfURI(id)
		if owner == "" {
			return nil, fmt.Errorf("%w: invalid Concrnt profile URI", adapter.ErrNotFound)
		}
		id = owner
	}
	return a.profileFor(ctx, id)
}

// FetchPost fetches a Concrnt message document and maps it to the common model.
func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	resolved, err := a.resolveDocument(ctx, objectID, "")
	if err != nil {
		return nil, err
	}
	return a.mapResolvedPost(ctx, objectID, resolved)
}

// CommittedPost maps a client-signed Concrnt commit envelope to a RemotePost
// immediately, so posts committed from KNOTIA appear in its timelines without
// waiting for the community timeline ingestion cycle.
// FetchAssociations returns like and emoji reaction associations attached to
// a Concrnt message URI through the server's net.concrnt.core.associations
// endpoint.
func (a *Adapter) FetchAssociations(ctx context.Context, targetURI string) ([]Association, error) {
	targetURI = strings.TrimSpace(targetURI)
	if !strings.HasPrefix(strings.ToLower(targetURI), "cckv://") {
		return nil, fmt.Errorf("%w: association target must be a cckv URI", adapter.ErrInvalidInput)
	}
	owner := ownerOfURI(targetURI)
	candidates := make([]string, 0, 2)
	addCandidate := func(base string) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			return
		}
		for _, c := range candidates {
			if c == base {
				return
			}
		}
		candidates = append(candidates, base)
	}
	if owner != "" {
		if domain, _, err := a.entityDomain(ctx, owner); err == nil {
			addCandidate(serverBaseForHost(domain))
		}
	}
	for _, base := range a.BaseURLs() {
		addCandidate(base)
	}
	var (
		items   []associationItem
		lastErr error
	)
	for _, base := range candidates {
		server, err := a.getServer(ctx, base)
		if err != nil {
			lastErr = err
			continue
		}
		endpoint, err := endpointURL(base, server, "net.concrnt.core.associations", map[string]string{
			"uri":   targetURI,
			"limit": "100",
		})
		if err != nil {
			lastErr = err
			continue
		}
		var resp struct {
			Items []associationItem `json:"items"`
		}
		if _, err := a.getJSON(ctx, endpoint, &resp); err != nil {
			lastErr = err
			continue
		}
		items = resp.Items
		lastErr = nil
		break
	}
	if lastErr != nil {
		return nil, lastErr
	}
	out := make([]Association, 0, len(items))
	for _, item := range items {
		rawDoc := strings.TrimSpace(item.Document)
		if rawDoc == "" {
			continue
		}
		var doc concrntDocument
		if json.Unmarshal([]byte(rawDoc), &doc) != nil {
			continue
		}
		schema := strings.ToLower(strings.TrimSpace(doc.Schema))
		if schema != schemaLikeAssociation && schema != schemaReactionAssociation {
			continue
		}
		author := strings.TrimSpace(doc.Author)
		if author == "" {
			continue
		}
		assoc := Association{
			CCFS:      strings.TrimSpace(item.CCFS),
			Author:    author,
			Handle:    "@" + author,
			Schema:    schema,
			Target:    strings.TrimSpace(doc.Associate),
			CreatedAt: doc.CreatedAt,
		}
		if schema == schemaReactionAssociation {
			var val struct {
				ImageURL  string `json:"imageUrl"`
				Shortcode string `json:"shortcode"`
			}
			if json.Unmarshal(doc.Value, &val) == nil {
				assoc.ImageURL = strings.TrimSpace(val.ImageURL)
				assoc.Shortcode = strings.TrimSpace(val.Shortcode)
			}
			if assoc.Shortcode == "" {
				assoc.Shortcode = assoc.ImageURL
			}
			if assoc.Shortcode == "" {
				continue
			}
		}
		if profile, err := a.profileFor(ctx, author); err == nil && profile != nil {
			assoc.Handle = profile.Handle
			assoc.DisplayName = profile.DisplayName
			assoc.AvatarURL = profile.AvatarURL
			assoc.Instance = profile.Instance
		}
		if assoc.DisplayName == "" {
			assoc.DisplayName = author
		}
		out = append(out, assoc)
	}
	return out, nil
}

type associationItem struct {
	CCFS     string `json:"ccfs"`
	Document string `json:"document"`
}

func (a *Adapter) CommittedPost(ctx context.Context, rawSigned []byte) (*adapter.RemotePost, error) {
	var envelope struct {
		Document string          `json:"document"`
		Proof    json.RawMessage `json:"proof"`
	}
	if err := json.Unmarshal(rawSigned, &envelope); err != nil || strings.TrimSpace(envelope.Document) == "" {
		return nil, fmt.Errorf("%w: signed document must contain a document string", adapter.ErrInvalidInput)
	}
	var doc concrntDocument
	if err := json.Unmarshal([]byte(envelope.Document), &doc); err != nil {
		return nil, fmt.Errorf("%w: document is not valid JSON", adapter.ErrInvalidInput)
	}
	objectID := strings.TrimSpace(doc.Key)
	if objectID == "" {
		return nil, fmt.Errorf("%w: committed document has no key", adapter.ErrInvalidInput)
	}
	resolved := &resolvedDocument{
		SD:  signedDocument{Document: envelope.Document, Proof: envelope.Proof},
		Doc: doc,
		Raw: rawSigned,
	}
	return a.mapResolvedPost(ctx, objectID, resolved)
}

// CommittedDeletionTarget extracts the target URI from a client-signed
// Concrnt delete document.
func (a *Adapter) CommittedDeletionTarget(rawSigned []byte) (string, error) {
	var envelope struct {
		Document string `json:"document"`
	}
	if err := json.Unmarshal(rawSigned, &envelope); err != nil || strings.TrimSpace(envelope.Document) == "" {
		return "", fmt.Errorf("%w: signed document must contain a document string", adapter.ErrInvalidInput)
	}
	var doc concrntDocument
	if err := json.Unmarshal([]byte(envelope.Document), &doc); err != nil {
		return "", fmt.Errorf("%w: document is not valid JSON", adapter.ErrInvalidInput)
	}
	if doc.Kind != "delete" {
		return "", fmt.Errorf("%w: document is not a delete operation", adapter.ErrInvalidInput)
	}
	var target string
	if err := json.Unmarshal(doc.Value, &target); err != nil || strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("%w: delete document value must be a target URI", adapter.ErrInvalidInput)
	}
	return strings.TrimSpace(target), nil
}

func (a *Adapter) mapResolvedPost(ctx context.Context, objectID string, resolved *resolvedDocument) (*adapter.RemotePost, error) {
	doc := resolved.Doc
	var val messageValue
	if len(doc.Value) > 0 {
		_ = json.Unmarshal(doc.Value, &val)
	}
	// Only message-like documents are mapped; community/reference documents are skipped.
	schema := strings.ToLower(strings.TrimSpace(doc.Schema))
	isMessageSchema := strings.Contains(schema, "/m/") || strings.Contains(schema, "/message/")
	body := strings.TrimSpace(val.Body)
	if !isMessageSchema && body == "" && len(val.Medias) == 0 {
		return nil, fmt.Errorf("%w: Concrnt document %s is not a message", adapter.ErrNotFound, objectID)
	}
	authorID := strings.TrimSpace(doc.Author)
	if authorID == "" {
		return nil, fmt.Errorf("%w: Concrnt document has no author", adapter.ErrNotFound)
	}
	profile, err := a.profileFor(ctx, authorID)
	if err != nil || profile == nil {
		profile = &adapter.RemoteProfile{
			Protocol: model.ProtocolConcrnt, ID: authorID, Handle: "@" + authorID,
			DisplayName: authorID,
		}
	} else {
		cp := *profile
		profile = &cp
	}
	if val.ProfileOverride != nil {
		if u := strings.TrimSpace(val.ProfileOverride.Username); u != "" {
			profile.DisplayName = u
		}
		if av := strings.TrimSpace(val.ProfileOverride.Avatar); av != "" {
			profile.AvatarURL = av
		}
	}
	attachments := make([]model.Attachment, 0, len(val.Medias))
	for _, m := range val.Medias {
		if strings.TrimSpace(m.MediaURL) == "" {
			continue
		}
		attachments = append(attachments, model.Attachment{
			URL: m.MediaURL, MediaType: m.MediaType, Description: m.AltText,
		})
	}
	inReplyTo := ""
	quoted := ""
	switch {
	case strings.Contains(schema, "/reply."):
		inReplyTo = strings.TrimSpace(val.TargetURI)
	case strings.Contains(schema, "/reroute."):
		quoted = strings.TrimSpace(val.TargetURI)
	}
	tags := make([]model.Tag, 0)
	seenTags := make(map[string]bool)
	for _, m := range hashtagPattern.FindAllStringSubmatch(body, -1) {
		if len(m) < 2 {
			continue
		}
		name := "#" + m[1]
		key := strings.ToLower(name)
		if !seenTags[key] {
			seenTags[key] = true
			tags = append(tags, model.Tag{Type: "hashtag", Name: name})
		}
	}
	sig := ""
	if len(resolved.SD.Proof) > 0 {
		var p proofInfo
		if json.Unmarshal(resolved.SD.Proof, &p) == nil {
			sig = p.Signature
			if sig == "" {
				sig = p.Href
			}
		}
	}
	createdAt := doc.CreatedAt
	if createdAt.IsZero() {
		createdAt = a.now()
	}
	object := strings.TrimSpace(doc.Key)
	if object == "" {
		object = strings.TrimSpace(resolved.SD.CCKV)
	}
	if object == "" {
		object = objectID
	}
	var community *model.CommunityInfo
	for _, dist := range doc.Distributes {
		if strings.Contains(dist, "/concrnt.world/communities/") {
			if info, cerr := a.communityInfo(ctx, dist, ""); cerr == nil {
				community = info
			} else {
				community = &model.CommunityInfo{
					URI: dist, Protocol: model.ProtocolConcrnt, Server: ownerOfURI(dist),
				}
			}
			break
		}
	}
	return &adapter.RemotePost{
		Protocol:           model.ProtocolConcrnt,
		ObjectID:           object,
		Author:             *profile,
		Content:            body,
		Visibility:         model.VisibilityPublic,
		CreatedAt:          createdAt,
		InReplyTo:          inReplyTo,
		QuotedPostID:       quoted,
		Attachments:        attachments,
		Tags:               tags,
		SignatureReference: sig,
		Raw:                resolved.Raw,
		Community:          community,
	}, nil
}

func (a *Adapter) communityInfo(ctx context.Context, uri, hintBase string) (*model.CommunityInfo, error) {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return nil, fmt.Errorf("%w: empty community URI", adapter.ErrNotFound)
	}
	now := a.now()
	a.cacheMu.RLock()
	entry, ok := a.communities[uri]
	a.cacheMu.RUnlock()
	if ok && now.Sub(entry.fetchedAt) < entityCacheTTL {
		info := entry.info
		return &info, nil
	}
	resolved, err := a.resolveDocument(ctx, uri, hintBase)
	if err != nil {
		return nil, err
	}
	var val struct {
		Name        string `json:"name"`
		Shortname   string `json:"shortname"`
		Description string `json:"description"`
		Banner      string `json:"banner"`
		Icon        string `json:"icon"`
	}
	_ = json.Unmarshal(resolved.Doc.Value, &val)
	info := model.CommunityInfo{
		URI: uri, Protocol: model.ProtocolConcrnt, Name: strings.TrimSpace(val.Name),
		Shortname: strings.TrimSpace(val.Shortname), Description: strings.TrimSpace(val.Description),
		Banner: strings.TrimSpace(val.Banner), Icon: strings.TrimSpace(val.Icon),
		Server: ownerOfURI(uri),
	}
	a.cacheMu.Lock()
	a.communities[uri] = communityCacheEntry{info: info, fetchedAt: now}
	a.cacheMu.Unlock()
	return &info, nil
}

func (a *Adapter) queryCommunities(ctx context.Context, baseURL string, server *serverInfo, order string) ([]Community, error) {
	endpoint, err := endpointURL(baseURL, server, "net.concrnt.core.query", map[string]string{
		"parent": "cckv://" + server.Domain + "/concrnt.world/communities",
		"limit":  "100",
		"order":  order,
	})
	if err != nil {
		return nil, err
	}
	var page struct {
		Items []signedDocument `json:"items"`
	}
	if _, err := a.getJSON(ctx, endpoint, &page); err != nil {
		return nil, err
	}
	out := make([]Community, 0, len(page.Items))
	for _, item := range page.Items {
		var doc concrntDocument
		if err := json.Unmarshal([]byte(item.Document), &doc); err != nil {
			continue
		}
		if doc.Schema != schemaCommunityTimeline {
			continue
		}
		uri := strings.TrimSpace(item.CCKV)
		if uri == "" {
			uri = strings.TrimSpace(doc.Key)
		}
		if uri == "" {
			continue
		}
		var val struct {
			Name        string `json:"name"`
			Shortname   string `json:"shortname"`
			Description string `json:"description"`
			Banner      string `json:"banner"`
			Icon        string `json:"icon"`
		}
		_ = json.Unmarshal(doc.Value, &val)
		community := Community{
			URI: uri, Name: strings.TrimSpace(val.Name), Shortname: strings.TrimSpace(val.Shortname),
			Description: strings.TrimSpace(val.Description), Banner: strings.TrimSpace(val.Banner),
			Icon: strings.TrimSpace(val.Icon), Server: server.Domain,
		}
		out = append(out, community)
		now := a.now()
		a.cacheMu.Lock()
		a.communities[uri] = communityCacheEntry{info: model.CommunityInfo{
			URI: uri, Protocol: model.ProtocolConcrnt, Name: community.Name, Shortname: community.Shortname,
			Description: community.Description, Banner: community.Banner, Icon: community.Icon, Server: community.Server,
		}, fetchedAt: now}
		a.cacheMu.Unlock()
	}
	return out, nil
}

// ListCommunities queries a Concrnt server for its public community timelines.
// It merges the newest and oldest pages so long-standing communities such as
// Arrival Lounge are included even on servers with many communities.
func (a *Adapter) ListCommunities(ctx context.Context, serverBase string) ([]Community, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(serverBase), "/")
	server, err := a.getServer(ctx, baseURL)
	if err != nil {
		return nil, err
	}
	newest, errDesc := a.queryCommunities(ctx, baseURL, server, "desc")
	oldest, errAsc := a.queryCommunities(ctx, baseURL, server, "asc")
	if errDesc != nil && errAsc != nil {
		return nil, errDesc
	}
	seen := make(map[string]bool)
	out := make([]Community, 0, len(newest)+len(oldest))
	for _, list := range [][]Community{newest, oldest} {
		for _, c := range list {
			if seen[c.URI] {
				continue
			}
			seen[c.URI] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// DiscoverCommunities aggregates public communities from all configured
// Concrnt servers.
func (a *Adapter) DiscoverCommunities(ctx context.Context) ([]model.CommunityInfo, error) {
	seen := make(map[string]bool)
	out := make([]model.CommunityInfo, 0)
	var lastErr error
	for _, base := range a.BaseURLs() {
		communities, err := a.ListCommunities(ctx, base)
		if err != nil {
			lastErr = err
			continue
		}
		for _, c := range communities {
			if seen[c.URI] {
				continue
			}
			seen[c.URI] = true
			out = append(out, model.CommunityInfo{
				URI: c.URI, Protocol: model.ProtocolConcrnt, Name: c.Name, Shortname: c.Shortname,
				Description: c.Description, Banner: c.Banner, Icon: c.Icon, Server: c.Server,
			})
		}
	}
	if len(out) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return out, nil
}

var allowedCommitSchemas = map[string]bool{
	"https://schema.concrnt.world/m/markdown.json":  true,
	"https://schema.concrnt.world/m/plaintext.json": true,
	"https://schema.concrnt.world/m/gfm.json":       true,
	"https://schema.concrnt.world/m/mfm.json":       true,
	"https://schema.concrnt.world/m/media.json":     true,
	"https://schema.concrnt.world/m/reply.json":     true,
	"https://schema.concrnt.world/m/reroute.json":   true,
}

var allowedDeleteSchemas = map[string]bool{
	"https://schema.concrnt.net/delete.json":   true,
	"https://schema.concrnt.world/delete.json": true,
}

// Commit forwards a client-signed Concrnt document to the author's home
// server. KNOTIA never sees the signing key; the Concrnt server validates the
// ECDSA signature and policy.
func (a *Adapter) Commit(ctx context.Context, signedDocument []byte) ([]byte, error) {
	if len(signedDocument) == 0 || len(signedDocument) > 1<<20 {
		return nil, fmt.Errorf("%w: signed document size is invalid", adapter.ErrInvalidInput)
	}
	var envelope struct {
		Document string `json:"document"`
		Proof    struct {
			Type      string `json:"type"`
			Signature string `json:"signature"`
			Key       string `json:"key"`
		} `json:"proof"`
	}
	if err := json.Unmarshal(signedDocument, &envelope); err != nil || strings.TrimSpace(envelope.Document) == "" {
		return nil, fmt.Errorf("%w: signed document must contain a document string", adapter.ErrInvalidInput)
	}
	if len(envelope.Proof.Signature) != 130 {
		return nil, fmt.Errorf("%w: signature must be 65-byte hex", adapter.ErrInvalidInput)
	}
	if _, err := hex.DecodeString(envelope.Proof.Signature); err != nil {
		return nil, fmt.Errorf("%w: signature is not valid hex", adapter.ErrInvalidInput)
	}
	var doc concrntDocument
	if err := json.Unmarshal([]byte(envelope.Document), &doc); err != nil {
		return nil, fmt.Errorf("%w: document is not valid JSON", adapter.ErrInvalidInput)
	}
	if !isCCID(doc.Author) {
		return nil, fmt.Errorf("%w: document author must be a Concrnt CCID", adapter.ErrInvalidInput)
	}
	switch envelope.Proof.Type {
	case "concrnt-ecrecover-direct":
		// Master-key proof; nothing else to validate here.
	case "concrnt-ecrecover-subkey":
		// CIP-13 subkey proof must reference the author's Enact document.
		key := strings.TrimSpace(envelope.Proof.Key)
		if !strings.HasPrefix(key, "cckv://"+doc.Author+"/keys/") {
			return nil, fmt.Errorf("%w: subkey proof key must reference the author's key document", adapter.ErrInvalidInput)
		}
	default:
		return nil, fmt.Errorf("%w: proof type must be concrnt-ecrecover-direct or concrnt-ecrecover-subkey", adapter.ErrInvalidInput)
	}
	switch doc.Kind {
	case "record":
		if !allowedCommitSchemas[doc.Schema] {
			return nil, fmt.Errorf("%w: unsupported Concrnt commit document kind/schema", adapter.ErrInvalidInput)
		}
		if !strings.HasPrefix(doc.Key, "cckv://"+doc.Author+"/concrnt.world/profiles/") {
			return nil, fmt.Errorf("%w: document key must belong to the author's profile", adapter.ErrInvalidInput)
		}
		if len(doc.Distributes) == 0 {
			return nil, fmt.Errorf("%w: document must specify at least one distribute timeline", adapter.ErrInvalidInput)
		}
	case "delete":
		if !allowedDeleteSchemas[doc.Schema] {
			return nil, fmt.Errorf("%w: unsupported Concrnt delete schema", adapter.ErrInvalidInput)
		}
		var target string
		if err := json.Unmarshal(doc.Value, &target); err != nil || strings.TrimSpace(target) == "" {
			return nil, fmt.Errorf("%w: delete document value must be a target URI", adapter.ErrInvalidInput)
		}
		target = strings.TrimSpace(target)
		if !strings.HasPrefix(target, "cckv://"+doc.Author+"/") && !strings.HasPrefix(target, "ccfs://"+doc.Author+"/") {
			return nil, fmt.Errorf("%w: delete target must belong to the author", adapter.ErrInvalidInput)
		}
	default:
		return nil, fmt.Errorf("%w: unsupported Concrnt commit document kind", adapter.ErrInvalidInput)
	}
	candidates := make([]string, 0, 2)
	addCandidate := func(base string) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base == "" {
			return
		}
		for _, c := range candidates {
			if c == base {
				return
			}
		}
		candidates = append(candidates, base)
	}
	if domain, _, err := a.entityDomain(ctx, doc.Author); err == nil {
		addCandidate(serverBaseForHost(domain))
	}
	for _, base := range a.BaseURLs() {
		addCandidate(base)
	}
	var lastErr error
	for _, base := range candidates {
		server, err := a.getServer(ctx, base)
		if err != nil {
			lastErr = err
			continue
		}
		endpoint, err := endpointURL(base, server, "net.concrnt.core.commit", nil)
		if err != nil {
			lastErr = err
			continue
		}
		body, status, err := a.postRaw(ctx, endpoint, signedDocument)
		if err != nil {
			lastErr = err
			continue
		}
		if status >= 200 && status < 300 {
			return body, nil
		}
		lastErr = fmt.Errorf("concrnt: commit to %s rejected (status %d): %s", base, status, strings.TrimSpace(string(body)))
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: no Concrnt server available for commit", adapter.ErrNotFound)
}

func (a *Adapter) postRaw(ctx context.Context, endpoint string, payload []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("concrnt: POST %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("concrnt: read commit response: %w", err)
	}
	return body, resp.StatusCode, nil
}

// TimelineRecent fetches recent entries from one or more Concrnt timelines.
func (a *Adapter) TimelineRecent(ctx context.Context, serverBase string, timelineURIs []string, limit int) ([]TimelineEntry, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(serverBase), "/")
	if len(timelineURIs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 16
	}
	server, err := a.getServer(ctx, baseURL)
	if err != nil {
		return nil, err
	}
	endpoint, err := endpointURL(baseURL, server, "net.concrnt.world.timeline.recent", map[string]string{
		"uris":  strings.Join(timelineURIs, ","),
		"limit": fmt.Sprintf("%d", limit),
	})
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Timestamp string `json:"timestamp"`
		Href      string `json:"href"`
		Source    string `json:"source"`
	}
	if _, err := a.getJSON(ctx, endpoint, &raw); err != nil {
		return nil, err
	}
	out := make([]TimelineEntry, 0, len(raw))
	for _, item := range raw {
		if strings.TrimSpace(item.Href) == "" {
			continue
		}
		ts, _ := time.Parse(time.RFC3339Nano, item.Timestamp)
		out = append(out, TimelineEntry{Href: item.Href, Timestamp: ts, Source: item.Source})
	}
	return out, nil
}

func unsupported(op string) error {
	return &adapter.CapabilityError{
		Protocol: model.ProtocolConcrnt,
		Reason:   fmt.Sprintf("Concrnt %s is not supported in the read-only adapter; Concrnt writes require client-held secp256k1 identity keys", op),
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
