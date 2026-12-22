package knp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const (
	defaultUserAgent = "KNOTIA/0.1 (KNP/0.1)"
	defaultTimeout   = 10 * time.Second
	maxKNPBody       = 2 << 20
	keyCacheTTL      = time.Hour
)

type keyCacheEntry struct {
	keys      []string
	fetchedAt time.Time
}

// Client performs outbound KNP requests: discovery, key resolution and signed
// activity delivery.
type Client struct {
	http      *http.Client
	userAgent string
	keyMu     sync.RWMutex
	key       *Key
	now       func() time.Time

	mu          sync.Mutex
	discoveries map[string]*Discovery // by domain
	origins     map[string]*Discovery // by base URL
	keys        map[string]keyCacheEntry
	resolve     func(domain string) (baseURL string, err error)
}

// SetKey replaces the signing key used for outbound requests.
func (c *Client) SetKey(key *Key) {
	c.keyMu.Lock()
	c.key = key
	c.keyMu.Unlock()
}

func (c *Client) signingKey() *Key {
	c.keyMu.RLock()
	defer c.keyMu.RUnlock()
	return c.key
}

// NewClient creates a KNP client that signs requests with key.
func NewClient(key *Key, now func() time.Time) *Client {
	if now == nil {
		now = time.Now
	}
	return &Client{
		http:        &http.Client{Timeout: defaultTimeout},
		userAgent:   defaultUserAgent,
		key:         key,
		now:         now,
		discoveries: make(map[string]*Discovery),
		origins:     make(map[string]*Discovery),
		keys:        make(map[string]keyCacheEntry),
	}
}

// SetResolver overrides how a remote instance domain maps to a base URL. By
// default "https://<domain>" is used; tests and development setups use this
// hook for http:// endpoints.
func (c *Client) SetResolver(fn func(domain string) (string, error)) {
	c.mu.Lock()
	c.resolve = fn
	c.mu.Unlock()
}

// ResolveKey implements KeyResolver by fetching the key document at keyId and
// returning the active public key.
func (c *Client) ResolveKey(ctx context.Context, keyID string) (string, error) {
	keys, err := c.ResolveKeys(ctx, keyID)
	if err != nil {
		return "", err
	}
	if len(keys) == 0 {
		return "", fmt.Errorf("knp: key document %s has no publicKey", keyID)
	}
	return keys[0], nil
}

// ResolveKeys implements KeySetResolver: it returns the active public key
// followed by unexpired previous public keys from the key document.
func (c *Client) ResolveKeys(ctx context.Context, keyID string) ([]string, error) {
	now := c.now()
	c.mu.Lock()
	if entry, ok := c.keys[keyID]; ok && now.Sub(entry.fetchedAt) < keyCacheTTL {
		keys := append([]string(nil), entry.keys...)
		c.mu.Unlock()
		return keys, nil
	}
	c.mu.Unlock()

	data, err := c.getJSON(ctx, keyID)
	if err != nil {
		return nil, fmt.Errorf("knp: fetch key %s: %w", keyID, err)
	}
	var doc KeyDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("knp: decode key %s: %w", keyID, err)
	}
	if doc.PublicKey == "" {
		return nil, fmt.Errorf("knp: key document %s has no publicKey", keyID)
	}
	if _, err := ParsePublicKey(doc.PublicKey); err != nil {
		return nil, err
	}
	keys := []string{doc.PublicKey}
	for _, prev := range doc.PreviousKeys {
		if prev.PublicKey == "" || !prev.ValidUntil.After(now) || prev.PublicKey == doc.PublicKey {
			continue
		}
		if _, err := ParsePublicKey(prev.PublicKey); err != nil {
			continue
		}
		keys = append(keys, prev.PublicKey)
	}
	c.mu.Lock()
	c.keys[keyID] = keyCacheEntry{keys: keys, fetchedAt: now}
	c.mu.Unlock()
	return append([]string(nil), keys...), nil
}

// RefreshKey drops the cached key document for keyID so the next resolution
// fetches fresh keys (used after a signature failure following a rotation).
func (c *Client) RefreshKey(keyID string) {
	if keyID == "" {
		return
	}
	c.mu.Lock()
	delete(c.keys, keyID)
	c.mu.Unlock()
}

// Discover fetches and caches the discovery document for a remote domain.
func (c *Client) Discover(ctx context.Context, domain string) (*Discovery, error) {
	c.mu.Lock()
	if d, ok := c.discoveries[domain]; ok {
		c.mu.Unlock()
		return d, nil
	}
	resolve := c.resolve
	c.mu.Unlock()

	base, err := c.baseURL(domain, resolve)
	if err != nil {
		return nil, err
	}
	d, err := c.discoverBase(ctx, base)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.discoveries[domain] = d
	c.mu.Unlock()
	return d, nil
}

func (c *Client) baseURL(domain string, resolve func(string) (string, error)) (string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return "", fmt.Errorf("knp: empty instance domain")
	}
	if resolve != nil {
		return resolve(domain)
	}
	if strings.HasPrefix(domain, "http://") || strings.HasPrefix(domain, "https://") {
		return strings.TrimRight(domain, "/"), nil
	}
	host := domain
	if h, _, err := net.SplitHostPort(domain); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	// Local development instances on loopback speak plain HTTP.
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return "http://" + strings.TrimRight(domain, "/"), nil
	}
	return "https://" + strings.TrimRight(domain, "/"), nil
}

func (c *Client) discoverBase(ctx context.Context, base string) (*Discovery, error) {
	base = strings.TrimRight(base, "/")
	c.mu.Lock()
	if d, ok := c.origins[base]; ok {
		c.mu.Unlock()
		return d, nil
	}
	c.mu.Unlock()

	data, err := c.getJSON(ctx, base+"/.well-known/knotia")
	if err != nil {
		return nil, fmt.Errorf("knp: discovery %s: %w", base, err)
	}
	var d Discovery
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, fmt.Errorf("knp: decode discovery %s: %w", base, err)
	}
	if d.Knotia == "" {
		return nil, fmt.Errorf("knp: %s is not a KNOTIA instance (missing knotia version)", base)
	}
	if d.Instance == "" {
		d.Instance = base
	}
	if d.Domain == "" {
		if u, err := url.Parse(d.Instance); err == nil {
			d.Domain = u.Host
		}
	}
	if d.Inbox == "" {
		d.Inbox = strings.TrimRight(d.Instance, "/") + "/knp/v1/inbox"
	}
	c.mu.Lock()
	c.origins[base] = &d
	c.mu.Unlock()
	return &d, nil
}

// senderDomain derives the instance domain that owns keyID by fetching the
// discovery document from the key's origin.
func (c *Client) senderDomain(ctx context.Context, keyID string) string {
	u, err := url.Parse(keyID)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	origin := u.Scheme + "://" + u.Host
	if d, err := c.discoverBase(ctx, origin); err == nil && d.Domain != "" {
		return d.Domain
	}
	return u.Host
}

// SendActivity signs the activity and delivers it to the discovered inbox of
// domain.
func (c *Client) SendActivity(ctx context.Context, domain string, activity *Activity) error {
	d, err := c.Discover(ctx, domain)
	if err != nil {
		return err
	}
	return c.SendToInbox(ctx, d.Inbox, activity)
}

// SendToInbox signs the activity and POSTs it to inboxURL. The embedded
// activity signature also covers sensitive fields (for example emoji), so the
// activity may be signed from outside without being re-signed here.
func (c *Client) SendToInbox(ctx context.Context, inboxURL string, activity *Activity) error {
	if activity.ID == "" {
		activity.ID = model.NewID("activity")
	}
	if activity.Published.IsZero() {
		activity.Published = c.now().UTC()
	}
	key := c.signingKey()
	// Ensure the embedded activity signature matches the transport key.
	if activity.Signature == nil {
		if err := SignActivity(key, activity); err != nil {
			return err
		}
	}
	body, err := json.Marshal(activity)
	if err != nil {
		return fmt.Errorf("knp: encode activity: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, inboxURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("knp: build inbox request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if err := SignRequest(req, body, key, c.now()); err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("knp: POST %s: %w", inboxURL, err)
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("knp: POST %s: status %d: %s", inboxURL, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

// FollowersPage is a page of a remote followers collection (or an incremental
// change page when Since is set).
type FollowersPage struct {
	ID         string   `json:"id"`
	Type       string   `json:"type"`
	TotalItems int      `json:"totalItems"`
	Items      []string `json:"items"`
	Added      []string `json:"added,omitempty"`
	Removed    []string `json:"removed,omitempty"`
	Offset     int      `json:"offset,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	Next       string   `json:"next,omitempty"`
	Since      string   `json:"since,omitempty"`
	Until      string   `json:"until,omitempty"`
}

// FollowerChanges is the accumulated result of an incremental followers sync.
type FollowerChanges struct {
	Added      []string
	Removed    []string
	TotalItems int
	Until      time.Time
}

func (c *Client) followersEndpoint(ctx context.Context, domain, userID string) (string, string, error) {
	d, err := c.Discover(ctx, domain)
	if err != nil {
		return "", "", err
	}
	base := strings.TrimRight(d.Instance, "/")
	return base + "/knp/v1/followers/" + url.PathEscape(userID), base + "/", nil
}

func validNextURL(next, basePrefix string) error {
	if !strings.HasPrefix(next, basePrefix) {
		return fmt.Errorf("knp: follower page next URL outside instance: %s", next)
	}
	return nil
}

// FetchFollowers retrieves a remote account's full followers collection by
// following pagination links.
func (c *Client) FetchFollowers(ctx context.Context, domain, userID string) ([]string, error) {
	endpoint, basePrefix, err := c.followersEndpoint(ctx, domain, userID)
	if err != nil {
		return nil, err
	}
	endpoint += "?limit=200"
	seen := make(map[string]bool)
	out := make([]string, 0)
	for page := 0; endpoint != "" && page < 1000; page++ {
		data, err := c.getJSON(ctx, endpoint)
		if err != nil {
			return nil, fmt.Errorf("knp: fetch followers %s: %w", userID, err)
		}
		var p FollowersPage
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("knp: decode followers %s: %w", userID, err)
		}
		for _, id := range p.Items {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		next := p.Next
		if next == "" {
			if p.TotalItems > p.Offset+len(p.Items) && len(p.Items) > 0 {
				next = fmt.Sprintf("%s?limit=%d&offset=%d", strings.SplitN(endpoint, "?", 2)[0], 200, p.Offset+len(p.Items))
			} else {
				break
			}
		}
		if err := validNextURL(next, basePrefix); err != nil {
			return nil, err
		}
		endpoint = next
	}
	return out, nil
}

// FetchFollowerChanges retrieves follower additions and removals since the
// given time, following pagination links.
func (c *Client) FetchFollowerChanges(ctx context.Context, domain, userID string, since time.Time) (*FollowerChanges, error) {
	endpoint, basePrefix, err := c.followersEndpoint(ctx, domain, userID)
	if err != nil {
		return nil, err
	}
	endpoint += "?since=" + url.QueryEscape(since.UTC().Format(time.RFC3339)) + "&limit=200"
	out := &FollowerChanges{}
	for page := 0; endpoint != "" && page < 1000; page++ {
		data, err := c.getJSON(ctx, endpoint)
		if err != nil {
			return nil, fmt.Errorf("knp: fetch follower changes %s: %w", userID, err)
		}
		var p FollowersPage
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("knp: decode follower changes %s: %w", userID, err)
		}
		out.Added = append(out.Added, p.Added...)
		out.Removed = append(out.Removed, p.Removed...)
		out.TotalItems = p.TotalItems
		if p.Until != "" {
			if t, err := time.Parse(time.RFC3339, p.Until); err == nil {
				out.Until = t
			}
		}
		if p.Next == "" {
			break
		}
		if err := validNextURL(p.Next, basePrefix); err != nil {
			return nil, err
		}
		endpoint = p.Next
	}
	return out, nil
}

// FetchUser fetches a remote actor document by URN or handle.
func (c *Client) FetchUser(ctx context.Context, domain, identifier string) (*ActorDocument, error) {
	d, err := c.Discover(ctx, domain)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(d.Instance, "/") + "/knp/v1/users/" + url.PathEscape(identifier)
	data, err := c.getJSON(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("knp: fetch user %s: %w", identifier, err)
	}
	var doc ActorDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("knp: decode user %s: %w", identifier, err)
	}
	if doc.ID == "" {
		return nil, fmt.Errorf("knp: user document for %s has no id", identifier)
	}
	if doc.Instance == "" {
		doc.Instance = domain
	}
	return &doc, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, endpoint)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxKNPBody))
	if err != nil {
		return nil, err
	}
	return body, nil
}
