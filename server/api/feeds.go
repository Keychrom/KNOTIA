package api

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxFeedItemsOut = 50
	feedDescription = "KNOTIA public timeline feed"
)

func (s *Server) feedsEnabled(w http.ResponseWriter) bool {
	if s.feeds == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "feeds are not enabled on this instance"))
		return false
	}
	return true
}

func (s *Server) handleListFeeds(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAccount(w, r); !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	feeds := s.feeds.List()
	writeJSON(w, http.StatusOK, map[string]any{"feeds": feeds, "count": len(feeds)})
}

func (s *Server) handleAddFeed(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	feed, err := s.feeds.Add(r.Context(), current.ID, req.URL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "feeds", "feed_id": feed.ID})
	writeJSON(w, http.StatusCreated, map[string]any{"feed": feed})
}

func (s *Server) handleDeleteFeed(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	feed, err := s.store.GetFeed(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if feed.AccountID != current.ID && current.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	if err := s.store.DeleteFeed(feed.ID); err != nil {
		s.writeError(w, err)
		return
	}
	s.feeds.UnsubscribeWebSub(r.Context(), feed.ID)
	s.hub.publish("refresh", map[string]any{"topic": "feeds", "feed_id": feed.ID})
	w.WriteHeader(http.StatusNoContent)
}

const (
	maxFeedFilterKeywords = 20
	maxFeedKeywordRunes   = 50
)

func normalizeFeedKeywords(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool)
	for _, value := range raw {
		kw := strings.TrimSpace(value)
		if kw == "" {
			continue
		}
		if utf8.RuneCountInString(kw) > maxFeedKeywordRunes {
			return nil, newInvalidInput(fmt.Sprintf("keyword %q is too long (max %d characters)", kw, maxFeedKeywordRunes))
		}
		key := strings.ToLower(kw)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, kw)
	}
	if len(out) > maxFeedFilterKeywords {
		return nil, newInvalidInput(fmt.Sprintf("too many filter keywords (max %d)", maxFeedFilterKeywords))
	}
	return out, nil
}

// handleUpdateFeed updates per-feed ingestion filters (include/exclude
// keywords and whether an item must have media attachments).
func (s *Server) handleUpdateFeed(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	feed, err := s.store.GetFeed(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if feed.AccountID != current.ID && current.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	var req struct {
		IncludeKeywords *[]string `json:"include_keywords"`
		ExcludeKeywords *[]string `json:"exclude_keywords"`
		RequireMedia    *bool     `json:"require_media"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if req.IncludeKeywords == nil && req.ExcludeKeywords == nil && req.RequireMedia == nil {
		s.writeError(w, newInvalidInput("provide include_keywords, exclude_keywords and/or require_media"))
		return
	}
	if req.IncludeKeywords != nil {
		keywords, err := normalizeFeedKeywords(*req.IncludeKeywords)
		if err != nil {
			s.writeError(w, err)
			return
		}
		feed.IncludeKeywords = keywords
	}
	if req.ExcludeKeywords != nil {
		keywords, err := normalizeFeedKeywords(*req.ExcludeKeywords)
		if err != nil {
			s.writeError(w, err)
			return
		}
		feed.ExcludeKeywords = keywords
	}
	if req.RequireMedia != nil {
		feed.RequireMedia = *req.RequireMedia
	}
	if err := s.store.SaveFeed(feed); err != nil {
		s.writeError(w, err)
		return
	}
	s.hub.publish("refresh", map[string]any{"topic": "feeds", "feed_id": feed.ID})
	writeJSON(w, http.StatusOK, map[string]any{"feed": feed})
}

func (s *Server) handleRefreshFeed(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !s.feedsEnabled(w) {
		return
	}
	feed, err := s.store.GetFeed(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if feed.AccountID != current.ID && current.Role != model.RoleAdmin {
		s.writeError(w, interop.ErrForbidden)
		return
	}
	newPosts, err := s.feeds.Refresh(r.Context(), feed)
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadGateway, "feed_fetch_failed", err.Error()))
		return
	}
	if newPosts > 0 {
		s.hub.publish("refresh", map[string]any{"topic": "posts", "feed_id": feed.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"feed": feed, "new_posts": newPosts})
}

func (s *Server) handleFeedItems(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 1, 200)
	viewerID := s.optionalAccountID(r)
	posts := s.filterPostsForViewer(s.store.ListFeedPosts(0), viewerID)
	if len(posts) > limit {
		posts = posts[:limit]
	}
	views := s.postViewsFor(posts, viewerID)
	writeJSON(w, http.StatusOK, map[string]any{"posts": views, "count": len(views)})
}

// feedPosts returns the public posts included in an outbound feed. When
// account is nil the instance-wide local public timeline is used.
func (s *Server) outboundFeedPosts(account *model.Account) []model.Post {
	var candidates []model.Post
	if account != nil {
		candidates = s.store.ListPostsByAuthor(account.ID, 0)
	} else {
		candidates = s.store.ListTimeline(0, model.ProtocolKnotia)
	}
	out := make([]model.Post, 0, maxFeedItemsOut)
	for _, p := range candidates {
		if p.Deleted || p.Source.Protocol != model.ProtocolKnotia {
			continue
		}
		if p.Author.LocalAccountID == "" {
			continue
		}
		// Only public posts are exported; unlisted/followers/private posts
		// are never widened into a public feed.
		if p.Visibility != model.VisibilityPublic {
			continue
		}
		if account != nil && p.Author.LocalAccountID != account.ID {
			continue
		}
		out = append(out, p)
		if len(out) >= maxFeedItemsOut {
			break
		}
	}
	return out
}

func (s *Server) feedMeta(r *http.Request) (*model.Account, string, string, string, error) {
	username := strings.TrimSpace(r.PathValue("username"))
	if username == "" {
		base := s.instanceURL
		if base == "" {
			base = "http://" + r.Host
		}
		return nil, "KNOTIA — " + s.domain, base + "/", instanceBaseURL(base), nil
	}
	account, err := s.store.GetAccountByUsername(username)
	if err != nil {
		return nil, "", "", "", interop.ErrNotFound
	}
	base := s.instanceURL
	if base == "" {
		base = "http://" + r.Host
	}
	title := account.DisplayName
	if title == "" {
		title = account.Handle
	}
	return account, title + " (" + account.Handle + ") — KNOTIA", base + "/users/" + account.Username, base, nil
}

func instanceBaseURL(base string) string {
	r := strings.TrimRight(base, "/")
	return r
}

func (s *Server) absolutePostMedia(base, raw string) string {
	if strings.HasPrefix(raw, "/") {
		return strings.TrimRight(base, "/") + raw
	}
	return raw
}

func postTitle(p model.Post) string {
	line := strings.TrimSpace(p.Content)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if line == "" {
		return "無題"
	}
	if utf8.RuneCountInString(line) > 100 {
		line = string([]rune(line)[:100]) + "…"
	}
	return line
}

func postPermalink(base string, p model.Post) string {
	base = strings.TrimRight(base, "/")
	return base + "/ap/objects/" + p.ID
}

type rssFeedXML struct {
	XMLName xml.Name      `xml:"rss"`
	Version string        `xml:"version,attr"`
	Channel rssChannelXML `xml:"channel"`
}

type rssChannelXML struct {
	Title         string       `xml:"title"`
	Link          string       `xml:"link"`
	Description   string       `xml:"description"`
	LastBuildDate string       `xml:"lastBuildDate,omitempty"`
	Items         []rssItemXML `xml:"item"`
}

type rssEnclosureXML struct {
	URL    string `xml:"url,attr"`
	Type   string `xml:"type,attr,omitempty"`
	Length string `xml:"length,attr,omitempty"`
}

type rssItemXML struct {
	Title       string           `xml:"title"`
	Link        string           `xml:"link"`
	GUID        rssGUIDXML       `xml:"guid"`
	PubDate     string           `xml:"pubDate"`
	Description string           `xml:"description"`
	Enclosure   *rssEnclosureXML `xml:"enclosure,omitempty"`
}

type rssGUIDXML struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

// handleRSSFeed serves an RSS 2.0 feed for the instance or a local account.
func (s *Server) handleRSSFeed(w http.ResponseWriter, r *http.Request) {
	account, title, link, base, err := s.feedMeta(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	posts := s.outboundFeedPosts(account)
	feed := rssFeedXML{
		Version: "2.0",
		Channel: rssChannelXML{
			Title:       title,
			Link:        link,
			Description: feedDescription,
		},
	}
	if len(posts) > 0 {
		feed.Channel.LastBuildDate = posts[0].CreatedAt.UTC().Format(time.RFC1123Z)
	}
	for _, p := range posts {
		item := rssItemXML{
			Title:       postTitle(p),
			Link:        postPermalink(base, p),
			GUID:        rssGUIDXML{IsPermaLink: "false", Value: p.ID},
			PubDate:     p.CreatedAt.UTC().Format(time.RFC1123Z),
			Description: p.Content,
		}
		if len(p.Attachments) > 0 && p.Attachments[0].URL != "" {
			item.Enclosure = &rssEnclosureXML{
				URL:  s.absolutePostMedia(base, p.Attachments[0].URL),
				Type: p.Attachments[0].MediaType,
			}
		}
		feed.Channel.Items = append(feed.Channel.Items, item)
	}
	s.writeXML(w, "application/rss+xml; charset=utf-8", feed)
}

type atomFeedXML struct {
	XMLName xml.Name       `xml:"feed"`
	Xmlns   string         `xml:"xmlns,attr"`
	ID      string         `xml:"id"`
	Title   string         `xml:"title"`
	Updated string         `xml:"updated"`
	Links   []atomLinkXML  `xml:"link"`
	Entries []atomEntryXML `xml:"entry"`
}

type atomLinkXML struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

type atomAuthorXML struct {
	Name string `xml:"name"`
}

type atomEntryXML struct {
	ID        string         `xml:"id"`
	Title     string         `xml:"title"`
	Link      atomLinkXML    `xml:"link"`
	Published string         `xml:"published"`
	Updated   string         `xml:"updated"`
	Author    *atomAuthorXML `xml:"author,omitempty"`
	Content   atomContentXML `xml:"content"`
}

type atomContentXML struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// handleAtomFeed serves an Atom 1.0 feed for the instance or a local account.
func (s *Server) handleAtomFeed(w http.ResponseWriter, r *http.Request) {
	account, title, link, base, err := s.feedMeta(r)
	if err != nil {
		s.writeError(w, err)
		return
	}
	posts := s.outboundFeedPosts(account)
	updated := s.clock().UTC()
	if len(posts) > 0 {
		updated = posts[0].CreatedAt.UTC()
	}
	self := strings.TrimRight(base, "/") + "/atom.xml"
	if account != nil {
		self = strings.TrimRight(base, "/") + "/users/" + account.Username + "/atom.xml"
	}
	feed := atomFeedXML{
		Xmlns:   "http://www.w3.org/2005/Atom",
		ID:      link,
		Title:   title,
		Updated: updated.Format(time.RFC3339),
		Links: []atomLinkXML{
			{Href: link, Rel: "alternate", Type: "text/html"},
			{Href: self, Rel: "self", Type: "application/atom+xml"},
		},
	}
	for _, p := range posts {
		created := p.CreatedAt.UTC()
		entryUpdated := created
		if p.UpdatedAt != nil {
			entryUpdated = p.UpdatedAt.UTC()
		}
		entry := atomEntryXML{
			ID:        p.ID,
			Title:     postTitle(p),
			Link:      atomLinkXML{Href: postPermalink(base, p), Rel: "alternate"},
			Published: created.Format(time.RFC3339),
			Updated:   entryUpdated.Format(time.RFC3339),
			Content:   atomContentXML{Type: "text", Value: p.Content},
		}
		if p.Author.DisplayName != "" || p.Author.Handle != "" {
			name := p.Author.DisplayName
			if name == "" {
				name = p.Author.Handle
			}
			entry.Author = &atomAuthorXML{Name: name}
		}
		feed.Entries = append(feed.Entries, entry)
	}
	s.writeXML(w, "application/atom+xml; charset=utf-8", feed)
}

func (s *Server) writeXML(w http.ResponseWriter, contentType string, doc any) {
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		s.writeError(w, fmt.Errorf("encode feed: %w", err))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(body)
	_, _ = w.Write([]byte("\n"))
}
