package feeds_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func rssDocument(extraItem bool) string {
	t1 := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	t2 := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
	items := fmt.Sprintf(`
    <item>
      <title>First Post</title>
      <link>https://example.com/posts/1</link>
      <guid>post-1</guid>
      <pubDate>%s</pubDate>
      <description><![CDATA[<p>Hello <b>world</b></p>]]></description>
      <category>go</category>
      <enclosure url="https://example.com/img.jpg" type="image/jpeg" />
    </item>
    <item>
      <title>Second Post</title>
      <link>https://example.com/posts/2</link>
      <guid>post-2</guid>
      <pubDate>%s</pubDate>
      <description>Plain second entry</description>
    </item>`, t1, t2)
	if extraItem {
		t3 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC).Format(time.RFC1123Z)
		items += fmt.Sprintf(`
    <item>
      <title>Third Post</title>
      <link>https://example.com/posts/3</link>
      <guid>post-3</guid>
      <pubDate>%s</pubDate>
      <description>Third entry</description>
    </item>`, t3)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Example Feed</title>
    <link>https://example.com/</link>
    <description>Example description</description>` + items + `
  </channel>
</rss>`
}

const atomDocument = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Atom Example</title>
  <link href="https://atom.example/" rel="alternate" />
  <author><name>Feed Author</name></author>
  <entry>
    <id>tag:atom.example,2026:entry-1</id>
    <title>Atom Entry &amp; More</title>
    <link href="https://atom.example/posts/1" rel="alternate" />
    <published>2026-12-20T10:00:00Z</published>
    <updated>2026-12-20T11:00:00Z</updated>
    <summary>Summary only</summary>
    <content type="html">&lt;p&gt;Atom &lt;b&gt;content&lt;/b&gt;&lt;/p&gt;</content>
    <category term="news" />
  </entry>
</feed>`

func TestFeedSubscriptionRefreshAndDedupe(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	var mu sync.Mutex
	rssBody := rssDocument(false)
	rssETag := `"v1"`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/feed.xml":
			if r.Header.Get("If-None-Match") == rssETag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", rssETag)
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = io.WriteString(w, rssBody)
		case "/atom.xml":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = io.WriteString(w, atomDocument)
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<html><head><link rel="alternate" type="application/rss+xml" title="Feed" href="/feed.xml"></head><body>site</body></html>`)
		case "/not-a-feed":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<html><head></head><body>no feed</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	st := store.NewMemory()
	svc := feeds.NewService(st, clock, testLogger())
	svc.SetAllowPrivate(true)
	ctx := context.Background()

	// Invalid URLs and non-feed pages are rejected.
	if _, err := svc.Add(ctx, "acct-1", "ftp://example.com/feed.xml"); !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("ftp URL error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.Add(ctx, "acct-1", srv.URL+"/not-a-feed"); !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("non-feed page error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.Add(ctx, "acct-1", srv.URL+"/missing"); !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("missing feed error = %v, want ErrInvalidInput", err)
	}

	feed, err := svc.Add(ctx, "acct-1", srv.URL+"/feed.xml")
	if err != nil {
		t.Fatalf("Add RSS: %v", err)
	}
	if feed.Protocol != model.ProtocolRSS || feed.Title != "Example Feed" || feed.SiteURL != "https://example.com/" || feed.LastStatus != "ok" {
		t.Fatalf("feed = %+v", feed)
	}
	if feed.ETag != `"v1"` || feed.LastFetchedAt == nil || feed.LastSuccessAt == nil {
		t.Errorf("feed cache metadata = %+v", feed)
	}
	posts := st.ListFeedPosts(10)
	if len(posts) != 2 {
		t.Fatalf("ingested posts = %d, want 2", len(posts))
	}
	newest := posts[0]
	if newest.Source.Protocol != model.ProtocolRSS || newest.Source.SourceObjectID != srv.URL+"/feed.xml#post-2" {
		t.Errorf("newest post provenance = %+v", newest.Source)
	}
	if newest.Content != "Plain second entry" || newest.Author.DisplayName != "Example Feed" || newest.Author.Instance != "example.com" {
		t.Errorf("newest post = %+v", newest)
	}
	if !newest.Visibility.Valid() || newest.Visibility != model.VisibilityPublic {
		t.Errorf("newest visibility = %q", newest.Visibility)
	}
	oldest := posts[1]
	if oldest.Content != "Hello world" {
		t.Errorf("HTML not stripped: %q", oldest.Content)
	}
	if len(oldest.Attachments) != 1 || oldest.Attachments[0].URL != "https://example.com/img.jpg" || oldest.Attachments[0].MediaType != "image/jpeg" {
		t.Errorf("attachments = %+v", oldest.Attachments)
	}
	if len(oldest.Tags) != 1 || oldest.Tags[0].Name != "#go" {
		t.Errorf("tags = %+v", oldest.Tags)
	}

	// Adding the same URL for the same account conflicts.
	if _, err := svc.Add(ctx, "acct-1", srv.URL+"/feed.xml"); !errors.Is(err, store.ErrConflict) {
		t.Errorf("duplicate feed error = %v, want ErrConflict", err)
	}

	// Refresh with matching ETag returns 304 and adds nothing.
	refreshed := *feed
	newPosts, err := svc.Refresh(ctx, &refreshed)
	if err != nil || newPosts != 0 {
		t.Fatalf("Refresh 304: new=%d err=%v", newPosts, err)
	}
	if len(st.ListFeedPosts(10)) != 2 {
		t.Errorf("posts after 304 = %d, want 2", len(st.ListFeedPosts(10)))
	}
	if refreshed.ETag != `"v1"` || refreshed.LastStatus != "ok" {
		t.Errorf("refreshed feed = %+v", refreshed)
	}

	// New content with a new ETag ingests only the new item.
	mu.Lock()
	rssBody = rssDocument(true)
	rssETag = `"v2"`
	mu.Unlock()
	refreshed2 := refreshed
	newPosts, err = svc.Refresh(ctx, &refreshed2)
	if err != nil || newPosts != 1 {
		t.Fatalf("Refresh new item: new=%d err=%v", newPosts, err)
	}
	posts = st.ListFeedPosts(10)
	if len(posts) != 3 || posts[0].Content != "Third entry" {
		t.Fatalf("posts after refresh = %+v", posts)
	}

	// Atom subscription.
	atomFeed, err := svc.Add(ctx, "acct-1", srv.URL+"/atom.xml")
	if err != nil {
		t.Fatalf("Add Atom: %v", err)
	}
	if atomFeed.Protocol != model.ProtocolAtom || atomFeed.Title != "Atom Example" || atomFeed.SiteURL != "https://atom.example/" {
		t.Fatalf("atom feed = %+v", atomFeed)
	}
	posts = st.ListFeedPosts(10)
	if len(posts) != 4 {
		t.Fatalf("posts after atom = %d, want 4", len(posts))
	}
	var atomPost *model.Post
	for i := range posts {
		if posts[i].Source.Protocol == model.ProtocolAtom {
			atomPost = &posts[i]
		}
	}
	if atomPost == nil {
		t.Fatalf("atom post not found")
	}
	if atomPost.Content != "Atom content" || atomPost.Author.DisplayName != "Feed Author" {
		t.Errorf("atom post = %+v", atomPost)
	}
	if atomPost.Source.SourceObjectID != srv.URL+"/atom.xml#tag:atom.example,2026:entry-1" {
		t.Errorf("atom source id = %q", atomPost.Source.SourceObjectID)
	}
	if !atomPost.CreatedAt.Equal(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("atom created_at = %v", atomPost.CreatedAt)
	}
	if len(atomPost.Tags) != 1 || atomPost.Tags[0].Name != "#news" {
		t.Errorf("atom tags = %+v", atomPost.Tags)
	}
	if len(atomPost.Attachments) != 0 {
		t.Errorf("unexpected atom attachments = %+v", atomPost.Attachments)
	}

	// HTML autodiscovery resolves to the feed URL; posts are deduplicated
	// across subscribers.
	discovered, err := svc.Add(ctx, "acct-2", srv.URL+"/page")
	if err != nil {
		t.Fatalf("Add discovered feed: %v", err)
	}
	if discovered.URL != srv.URL+"/feed.xml" || discovered.Protocol != model.ProtocolRSS {
		t.Errorf("discovered feed = %+v", discovered)
	}
	if len(st.ListFeedPosts(10)) != 4 {
		t.Errorf("discovery should not duplicate posts: %d", len(st.ListFeedPosts(10)))
	}

	// SSRF guard blocks loopback hosts unless explicitly allowed.
	strict := feeds.NewService(st, clock, testLogger())
	if _, err := strict.Add(ctx, "acct-1", srv.URL+"/feed.xml"); !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("loopback feed without allowPrivate error = %v, want ErrInvalidInput", err)
	}
}

func TestDiscoverFeedURL(t *testing.T) {
	doc := []byte(`<html><head>
		<link rel="stylesheet" href="/style.css">
		<link href="/blog/atom.xml" rel="alternate" type="application/atom+xml">
	</head></html>`)
	got := feeds.DiscoverFeedURL(doc, "https://example.com/blog/")
	if got != "https://example.com/blog/atom.xml" {
		t.Errorf("DiscoverFeedURL = %q", got)
	}
	if got := feeds.DiscoverFeedURL([]byte(`<html></html>`), "https://example.com/"); got != "" {
		t.Errorf("DiscoverFeedURL without link = %q", got)
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, err := feeds.Parse([]byte("not xml at all"), "https://example.com/"); err == nil {
		t.Errorf("Parse(garbage) succeeded")
	}
	if _, err := feeds.Parse([]byte(`<rss version="2.0"><channel><title></title></channel></rss>`), "https://example.com/"); err != nil {
		t.Errorf("Parse(empty rss channel): %v", err)
	}
	if !strings.Contains(feeds.StripHTML("<script>evil()</script><p>Hi &amp; bye</p>"), "Hi & bye") {
		t.Errorf("StripHTML = %q", feeds.StripHTML("<script>evil()</script><p>Hi &amp; bye</p>"))
	}
}
