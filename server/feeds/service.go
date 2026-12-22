package feeds

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	defaultInterval    = 15 * time.Minute
	maxFeedBytes       = 2 << 20 // 2 MiB
	maxItemsPerFetch   = 50
	requestTimeout     = 15 * time.Second
	userAgent          = "KNOTIA/0.8 (+feed reader)"
	lastErrorMaxLength = 300
)

// Service fetches subscribed RSS/Atom feeds and ingests entries as posts.
type Service struct {
	store        *store.Memory
	clock        func() time.Time
	logger       *slog.Logger
	client       *http.Client
	interval     time.Duration
	mu           sync.Mutex // serializes feed refreshes
	allowPrivate atomic.Bool
	instanceURL  atomic.Value // public base URL for WebSub callbacks
}

// NewService creates a feed service with an SSRF-guarded HTTP client.
func NewService(st *store.Memory, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &Service{
		store:    st,
		clock:    clock,
		logger:   logger,
		interval: defaultInterval,
	}
	s.instanceURL.Store("")
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if !s.allowPrivate.Load() && isBlockedIP(ip) {
				return errors.New("feeds: destination host is not publicly routable")
			}
			return nil
		},
	}
	s.client = &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
			MaxIdleConns:          10,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("feeds: too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("feeds: redirect to unsupported scheme")
			}
			return nil
		},
	}
	return s
}

// SetAllowPrivate allows fetching feeds from loopback/private addresses.
// Disabled by default to prevent SSRF; enable only for trusted local setups.
func (s *Service) SetAllowPrivate(allow bool) {
	s.allowPrivate.Store(allow)
}

// SetInterval changes the background refresh interval.
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.interval = d
	}
}

// List returns all subscriptions.
func (s *Service) List() []model.Feed {
	return s.store.ListFeeds()
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	return false
}

func normalizeFeedURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: feed URL is required", interop.ErrInvalidInput)
	}
	if len(raw) > 2000 {
		return "", fmt.Errorf("%w: feed URL is too long", interop.ErrInvalidInput)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("%w: feed URL must be an http(s) URL", interop.ErrInvalidInput)
	}
	return u.String(), nil
}

type fetchOutcome struct {
	parsed       *Parsed
	etag         string
	lastModified string
	finalURL     string
	notModified  bool
}

// fetchFeed performs a conditional GET and parses the result. If the response
// is HTML, it attempts feed autodiscovery once.
func (s *Service) fetchFeed(ctx context.Context, feedURL, etag, lastModified string, allowDiscovery bool) (*fetchOutcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid feed URL: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, text/html;q=0.8, */*;q=0.1")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not fetch feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return &fetchOutcome{notModified: true, etag: etag, lastModified: lastModified, finalURL: feedURL}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("feed returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("could not read feed: %w", err)
	}
	if len(data) > maxFeedBytes {
		return nil, errors.New("feed document exceeds 2 MiB limit")
	}
	finalURL := feedURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if allowDiscovery && looksLikeHTML(contentType, data) {
		discovered := DiscoverFeedURL(data, finalURL)
		if discovered == "" {
			return nil, fmt.Errorf("%w: no RSS or Atom feed link was found on the page", interop.ErrInvalidInput)
		}
		parsed, err := s.fetchFeed(ctx, discovered, "", "", false)
		if err != nil {
			return nil, err
		}
		return parsed, nil
	}
	parsed, err := Parse(data, finalURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err)
	}
	return &fetchOutcome{
		parsed:       parsed,
		etag:         resp.Header.Get("ETag"),
		lastModified: resp.Header.Get("Last-Modified"),
		finalURL:     finalURL,
	}, nil
}

func looksLikeHTML(contentType string, data []byte) bool {
	if strings.Contains(contentType, "text/html") || strings.Contains(contentType, "application/xhtml") {
		return true
	}
	trimmed := strings.ToLower(strings.TrimSpace(string(data[:min(len(data), 512)])))
	return strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html")
}

var (
	linkTagRe = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)([a-z0-9:_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

// DiscoverFeedURL finds an RSS/Atom autodiscovery <link> in an HTML document
// and resolves it against baseURL.
func DiscoverFeedURL(htmlDoc []byte, baseURL string) string {
	base, _ := url.Parse(baseURL)
	best := ""
	for _, tag := range linkTagRe.FindAllString(string(htmlDoc), -1) {
		attrs := make(map[string]string)
		for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
			key := strings.ToLower(m[1])
			val := firstNonEmpty(m[2], m[3], m[4])
			attrs[key] = val
		}
		rel := strings.ToLower(attrs["rel"])
		if !strings.Contains(rel, "alternate") {
			continue
		}
		typ := strings.ToLower(attrs["type"])
		href := strings.TrimSpace(attrs["href"])
		if href == "" {
			continue
		}
		if strings.Contains(typ, "rss") || strings.Contains(typ, "atom") {
			return resolveRef(base, href)
		}
		if typ == "application/xml" || typ == "text/xml" {
			best = resolveRef(base, href)
		}
	}
	return best
}

// Add validates, fetches and stores a new feed subscription, then ingests its
// current items. A site URL with autodiscovery links is resolved to the feed.
func (s *Service) Add(ctx context.Context, accountID, rawURL string) (*model.Feed, error) {
	feedURL, err := normalizeFeedURL(rawURL)
	if err != nil {
		return nil, err
	}
	out, err := s.fetchFeed(ctx, feedURL, "", "", true)
	if err != nil {
		if errors.Is(err, interop.ErrInvalidInput) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", interop.ErrInvalidInput, err)
	}
	if out.parsed == nil {
		return nil, fmt.Errorf("%w: empty feed", interop.ErrInvalidInput)
	}
	now := s.clock().UTC()
	feed := &model.Feed{
		ID:            model.NewID("feed"),
		AccountID:     accountID,
		URL:           out.finalURL,
		Title:         out.parsed.Title,
		SiteURL:       out.parsed.SiteURL,
		Protocol:      out.parsed.Protocol,
		ETag:          out.etag,
		LastModified:  out.lastModified,
		LastFetchedAt: &now,
		LastSuccessAt: &now,
		LastStatus:    "ok",
		CreatedAt:     now,
	}
	if err := s.store.AddFeed(feed); err != nil {
		return nil, err
	}
	if _, err := s.ingest(feed, out.parsed.Items); err != nil {
		s.logger.Warn("feed ingest failed", "feed", feed.URL, "err", err)
	}
	s.syncWebSub(ctx, feed, out.parsed)
	return feed, nil
}

// Refresh re-fetches a subscription, ingesting any new items. It records the
// outcome on the feed and returns the number of new posts.
func (s *Service) Refresh(ctx context.Context, feed *model.Feed) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock().UTC()
	out, err := s.fetchFeed(ctx, feed.URL, feed.ETag, feed.LastModified, true)
	feed.LastFetchedAt = &now
	if err != nil {
		feed.LastStatus = "error"
		feed.LastError = truncate(err.Error(), lastErrorMaxLength)
		_ = s.store.SaveFeed(feed)
		return 0, err
	}
	if out.notModified {
		feed.LastStatus = "ok"
		feed.LastError = ""
		feed.LastSuccessAt = &now
		if err := s.store.SaveFeed(feed); err != nil {
			return 0, err
		}
		return 0, nil
	}
	if out.parsed.Title != "" {
		feed.Title = out.parsed.Title
	}
	if out.parsed.SiteURL != "" {
		feed.SiteURL = out.parsed.SiteURL
	}
	feed.Protocol = out.parsed.Protocol
	feed.ETag = out.etag
	feed.LastModified = out.lastModified
	feed.LastStatus = "ok"
	feed.LastError = ""
	feed.LastSuccessAt = &now
	newPosts, ingestErr := s.ingest(feed, out.parsed.Items)
	if err := s.store.SaveFeed(feed); err != nil {
		return newPosts, err
	}
	s.syncWebSub(ctx, feed, out.parsed)
	return newPosts, ingestErr
}

// truncate shortens s to at most max runes.
func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

// ingest maps new feed entries to posts with preserved provenance. Items are
// de-duplicated by feed URL + item ID/link.
func (s *Service) ingest(feed *model.Feed, items []Item) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	ordered := append([]Item(nil), items...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ti, tj := itemTime(ordered[i]), itemTime(ordered[j])
		return ti.After(tj)
	})
	if len(ordered) > maxItemsPerFetch {
		ordered = ordered[:maxItemsPerFetch]
	}
	now := s.clock().UTC()
	siteHost := ""
	if u, err := url.Parse(feed.SiteURL); err == nil && u.Hostname() != "" {
		siteHost = u.Hostname()
	}
	if siteHost == "" {
		if u, err := url.Parse(feed.URL); err == nil {
			siteHost = u.Hostname()
		}
	}
	authorID := "feed:" + feed.URL
	created := 0
	for _, item := range ordered {
		content := StripHTML(item.Content)
		title := strings.TrimSpace(item.Title)
		if content == "" {
			content = title
		}
		attachments := feedAttachments(item, title)
		if content == "" && len(attachments) == 0 {
			continue
		}
		if !feedAllowsItem(feed, content, title, attachments) {
			continue
		}
		rawID := strings.TrimSpace(item.ID)
		if rawID == "" {
			rawID = strings.TrimSpace(item.Link)
		}
		if rawID == "" {
			sum := sha256.Sum256([]byte(feed.URL + "|" + title + "|" + item.Published.String()))
			rawID = "sha256:" + hex.EncodeToString(sum[:16])
		}
		sourceKey := feed.URL + "#" + rawID
		if _, err := s.store.FindPostBySource(feed.Protocol, sourceKey); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return created, err
		}
		postID := interop.CanonicalRemoteID(feed.Protocol, sourceKey)
		createdAt := itemTime(item)
		if createdAt.IsZero() {
			createdAt = now
		}
		if createdAt.After(now.Add(5 * time.Minute)) {
			createdAt = now
		}
		displayName := feed.Title
		if item.Author != "" {
			displayName = item.Author
		}
		if displayName == "" {
			displayName = siteHost
		}
		author := model.Author{
			Protocol:    feed.Protocol,
			ID:          authorID,
			Handle:      siteHost,
			DisplayName: displayName,
			Instance:    siteHost,
		}
		post := model.Post{
			ID:         postID,
			Author:     author,
			Content:    content,
			Visibility: model.VisibilityPublic,
			CreatedAt:  createdAt,
			Source: model.Source{
				Protocol:           feed.Protocol,
				CanonicalObjectID:  postID,
				SourceObjectID:     sourceKey,
				SourceAuthorID:     author.ID,
				SourceInstance:     siteHost,
				OriginalTimestamp:  createdAt,
				ReceivedTimestamp:  now,
				SignatureReference: feed.URL,
			},
		}
		post.Attachments = attachments
		for _, c := range item.Categories {
			name := strings.TrimSpace(c)
			if name == "" {
				continue
			}
			if !strings.HasPrefix(name, "#") {
				name = "#" + name
			}
			post.Tags = append(post.Tags, model.Tag{Type: "hashtag", Name: name})
		}
		if raw, err := json.Marshal(item); err == nil {
			post.Original = raw
		}
		if err := s.store.CreatePost(&post); err != nil {
			if errors.Is(err, store.ErrConflict) {
				continue
			}
			return created, err
		}
		created++
	}
	return created, nil
}

// feedAllowsItem applies per-feed filter rules: exclude keywords (drop if any
// match), include keywords (keep only if at least one matches), and the
// require-media option.
func feedAllowsItem(feed *model.Feed, content, title string, attachments []model.Attachment) bool {
	if feed.RequireMedia && len(attachments) == 0 {
		return false
	}
	text := strings.ToLower(content + " " + title)
	for _, kw := range feed.ExcludeKeywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(text, kw) {
			return false
		}
	}
	if len(feed.IncludeKeywords) > 0 {
		matched := false
		for _, kw := range feed.IncludeKeywords {
			kw = strings.ToLower(strings.TrimSpace(kw))
			if kw != "" && strings.Contains(text, kw) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// feedAttachments maps feed enclosures (images, audio, video) to post
// attachments, preserving order and capping at four items.
func feedAttachments(item Item, description string) []model.Attachment {
	out := make([]model.Attachment, 0, 4)
	seen := make(map[string]bool)
	add := func(rawURL, mediaType string) {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" || seen[rawURL] || len(out) >= 4 {
			return
		}
		if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
			return
		}
		mt := strings.ToLower(strings.TrimSpace(mediaType))
		if mt == "" {
			mt = inferMediaType(rawURL)
		}
		if !strings.HasPrefix(mt, "image/") && !strings.HasPrefix(mt, "audio/") && !strings.HasPrefix(mt, "video/") {
			return
		}
		seen[rawURL] = true
		out = append(out, model.Attachment{URL: rawURL, MediaType: mt, Description: description})
	}
	for _, enc := range item.Enclosures {
		add(enc.URL, enc.MediaType)
	}
	if len(out) == 0 && item.ImageURL != "" {
		mt := item.MediaType
		if mt == "" {
			mt = "image/*"
		}
		add(item.ImageURL, mt)
	}
	return out
}

func itemTime(it Item) time.Time {
	if !it.Published.IsZero() {
		return it.Published
	}
	return it.Updated
}

// RefreshAll refreshes every subscription, logging individual failures.
func (s *Service) RefreshAll(ctx context.Context) {
	for _, f := range s.store.ListFeeds() {
		if ctx.Err() != nil {
			return
		}
		feed := f
		if _, err := s.Refresh(ctx, &feed); err != nil {
			s.logger.Warn("feed refresh failed", "feed", feed.URL, "err", err)
		}
	}
}

// Run refreshes all subscriptions periodically until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	interval := s.interval
	if interval <= 0 {
		interval = defaultInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RefreshAll(ctx)
		}
	}
}
