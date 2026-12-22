package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	feedsadapter "github.com/knotia-project/knotia/adapters/feeds"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	feedssvc "github.com/knotia-project/knotia/server/feeds"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func newFeedsTestHandler(t *testing.T) (http.Handler, *store.Memory) {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(feedsadapter.NewRSS(), feedsadapter.NewAtom())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "knotia.test", "*", logger, clock)
	feedSvc := feedssvc.NewService(st, clock, logger)
	feedSvc.SetAllowPrivate(true)
	srv.SetFeeds(feedSvc)
	srv.SetInstanceURL("https://knotia.test")
	return srv.Handler(), st
}

func TestFeedsAPIAndOutboundFeeds(t *testing.T) {
	h, _ := newFeedsTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Create public, unlisted and private posts for outbound feed filtering.
	_, created := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Hello outbound feed", "visibility": "public",
	}, aliceToken)
	postID := created["post"].(map[string]any)["id"].(string)
	doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Unlisted entry", "visibility": "unlisted",
	}, aliceToken)
	doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Secret entry", "visibility": "private",
	}, aliceToken)
	doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Bob public entry", "visibility": "public",
	}, bobToken)

	// Instance RSS feed.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/feed.xml", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/rss+xml") {
		t.Fatalf("instance RSS: status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Hello outbound feed") || !strings.Contains(body, "Bob public entry") {
		t.Errorf("instance RSS missing public posts: %s", body)
	}
	if strings.Contains(body, "Unlisted entry") || strings.Contains(body, "Secret entry") {
		t.Errorf("instance RSS leaked non-public posts: %s", body)
	}
	if !strings.Contains(body, "https://knotia.test/ap/objects/"+postID) {
		t.Errorf("instance RSS missing post permalink: %s", body)
	}

	// Instance Atom feed.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/atom.xml", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/atom+xml") {
		t.Fatalf("instance Atom: status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body = rec.Body.String()
	if !strings.Contains(body, `xmlns="http://www.w3.org/2005/Atom"`) || !strings.Contains(body, "Hello outbound feed") || strings.Contains(body, "Secret entry") {
		t.Errorf("instance Atom body unexpected: %s", body)
	}

	// Per-user feeds only include that user's public posts.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/alice/feed.xml", nil))
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Hello outbound feed") || strings.Contains(body, "Bob public entry") {
		t.Errorf("alice RSS status=%d body=%s", rec.Code, body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/alice/atom.xml", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello outbound feed") {
		t.Errorf("alice Atom status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/nobody/feed.xml", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown user feed status=%d, want 404", rec.Code)
	}

	// Remote RSS server for subscriptions.
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.xml" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<?xml version="1.0"?>
<rss version="2.0"><channel><title>Remote Feed</title><link>https://remote.example/</link>
<item><guid>remote-1</guid><title>Remote entry</title><link>https://remote.example/1</link>
<pubDate>Mon, 21 Dec 2026 09:00:00 +0000</pubDate><description>From &lt;b&gt;remote&lt;/b&gt;</description></item>
</channel></rss>`)
	}))
	defer remote.Close()

	// Listing and adding require authentication.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/feeds", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": remote.URL}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid feed url (missing path) status=%d, want 400", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": remote.URL + "/feed.xml"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	feed := out["feed"].(map[string]any)
	feedID := feed["id"].(string)
	if feed["protocol"] != string(model.ProtocolRSS) || feed["title"] != "Remote Feed" {
		t.Errorf("added feed = %v", feed)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("list feeds: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds/items", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("feed items: status=%d body=%s", rec.Code, rec.Body.String())
	}
	itemPost := out["posts"].([]any)[0].(map[string]any)
	if itemPost["content"] != "From remote" {
		t.Errorf("feed item content = %v", itemPost["content"])
	}
	if itemPost["source"].(map[string]any)["protocol"] != string(model.ProtocolRSS) {
		t.Errorf("feed item source = %v", itemPost["source"])
	}

	// Ownership checks on refresh/delete.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feeds/"+feedID+"/refresh", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign refresh status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/feeds/"+feedID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign delete status=%d, want 403", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/feeds/"+feedID+"/refresh", nil, aliceToken)
	if rec.Code != http.StatusOK || out["new_posts"].(float64) != 0 {
		t.Fatalf("refresh feed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/feeds/"+feedID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete feed status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("feeds after delete = %s", rec.Body.String())
	}

	// Capability matrix advertises RSS and Atom.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities status=%d", rec.Code)
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"protocol":"rss"`) || !strings.Contains(string(raw), `"protocol":"atom"`) {
		t.Errorf("capability matrix missing rss/atom: %s", raw)
	}
}
