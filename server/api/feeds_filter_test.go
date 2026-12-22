package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestFeedFilters(t *testing.T) {
	h, _ := newFeedsTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	var mu sync.Mutex
	feedXML := `<?xml version="1.0"?><rss version="2.0"><channel><title>Filtered Feed</title><link>https://filter.example/</link>
<item><guid>init-1</guid><title>Initial item</title><description>initial body</description></item>
</channel></rss>`
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		body := feedXML
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, body)
	}))
	defer remote.Close()

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": remote.URL + "/feed.xml"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	feedID := out["feed"].(map[string]any)["id"].(string)

	// Validation and ownership of PATCH.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty feed patch status=%d, want 400", rec.Code)
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = "kw" + strings.Repeat("x", i)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{
		"include_keywords": many,
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("too many keywords status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{
		"include_keywords": []string{strings.Repeat("a", 51)},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("long keyword status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{"include_keywords": []string{"go"}}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign feed patch status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{"include_keywords": []string{"go"}})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated feed patch status=%d, want 401", rec.Code)
	}

	// Configure include=go, exclude=beta.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{
		"include_keywords": []string{"Go", "go", " rust "},
		"exclude_keywords": []string{"beta"},
		"require_media":    false,
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch filters: status=%d body=%s", rec.Code, rec.Body.String())
	}
	updatedFeed := out["feed"].(map[string]any)
	if len(updatedFeed["include_keywords"].([]any)) != 2 || updatedFeed["include_keywords"].([]any)[0] != "Go" {
		t.Errorf("normalized include keywords = %v", updatedFeed["include_keywords"])
	}

	// Next refresh returns three new items; only the one matching include and
	// not matching exclude is ingested.
	mu.Lock()
	feedXML = `<?xml version="1.0"?><rss version="2.0"><channel><title>Filtered Feed</title><link>https://filter.example/</link>
<item><guid>new-1</guid><title>Go 2.0 released</title><description>great news</description></item>
<item><guid>new-2</guid><title>Python 4 released</title><description>not matching</description></item>
<item><guid>new-3</guid><title>Go beta 3</title><description>excluded by keyword</description></item>
</channel></rss>`
	mu.Unlock()
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/feeds/"+feedID+"/refresh", nil, aliceToken)
	if rec.Code != http.StatusOK || out["new_posts"].(float64) != 1 {
		t.Fatalf("refresh with filters: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds/items?limit=50", nil)
	body := mustJSON(out["posts"])
	if !containsAny(body, "#new-1") || containsAny(body, "#new-2", "#new-3") {
		t.Errorf("filtered items unexpected: %s", body)
	}

	// require_media filters out items without attachments.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/feeds/"+feedID, map[string]any{
		"include_keywords": []string{},
		"exclude_keywords": []string{},
		"require_media":    true,
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch require_media status=%d body=%s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	feedXML = `<?xml version="1.0"?><rss version="2.0"><channel><title>Filtered Feed</title><link>https://filter.example/</link>
<item><guid>new-4</guid><title>Text only item</title><description>no media</description></item>
<item><guid>new-5</guid><title>Podcast episode</title><description>with audio</description>
  <enclosure url="https://filter.example/ep.mp3" type="audio/mpeg" length="10" /></item>
</channel></rss>`
	mu.Unlock()
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/feeds/"+feedID+"/refresh", nil, aliceToken)
	if rec.Code != http.StatusOK || out["new_posts"].(float64) != 1 {
		t.Fatalf("refresh require_media: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/feeds/items?limit=50", nil)
	body = mustJSON(out["posts"])
	if !containsAny(body, "#new-5", "audio/mpeg") || containsAny(body, "#new-4") {
		t.Errorf("require_media items unexpected: %s", body)
	}
}
