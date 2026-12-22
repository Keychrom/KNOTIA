package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func doRaw(t *testing.T, h http.Handler, method, path, contentType string, body []byte, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAccountExportImport(t *testing.T) {
	h, _ := newFeedsTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, bobAcc := registerAccount(t, h, "bob")
	carolID, carolToken, carolAcc := registerAccount(t, h, "carol")
	_ = bobToken
	bobHandle := bobAcc["handle"].(string)

	// Alice fills in a profile, posts (one with a poll), follows Bob, saves a
	// timeline view and subscribes to a feed.
	rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{
		"display_name": "Alice Export", "bio": "portable bio",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update profile: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "exported public post", "visibility": "public",
		"poll": map[string]any{"options": []string{"Yes", "No"}, "multiple": false},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create public post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "exported private post", "visibility": "private",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create private post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{
		"target": "knotia:" + bobHandle,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", map[string]any{
		"name": "Export View", "protocols": []string{"nostr", "rss"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create view: status=%d body=%s", rec.Code, rec.Body.String())
	}

	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Export Feed</title><link>https://remote.example/</link><item><guid>e1</guid><title>E1</title><description>entry</description></item></channel></rss>`)
	}))
	defer remote.Close()
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feeds", map[string]any{"url": remote.URL + "/feed.xml"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add feed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Export.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/accounts/me/export", "", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "knotia-export-alice-") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "token") {
		t.Errorf("export leaked secrets: %s", rec.Body.String())
	}
	var archive map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &archive); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if archive["format"] != "knotia-account-export" || archive["version"].(float64) != 1 {
		t.Fatalf("archive header = %v / %v", archive["format"], archive["version"])
	}
	if len(archive["posts"].([]any)) != 2 {
		t.Errorf("exported posts = %d, want 2", len(archive["posts"].([]any)))
	}
	if len(archive["feeds"].([]any)) != 1 || len(archive["timeline_views"].([]any)) != 1 || len(archive["following"].([]any)) != 1 {
		t.Errorf("exported collections: feeds=%v views=%v following=%v", archive["feeds"], archive["timeline_views"], archive["following"])
	}
	exportedBody := rec.Body.Bytes()

	// Auth required for both directions.
	if rec := doRaw(t, h, http.MethodGet, "/api/v1/accounts/me/export", "", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated export status=%d, want 401", rec.Code)
	}
	if rec := doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", exportedBody, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated import status=%d, want 401", rec.Code)
	}
	// Validation errors.
	for _, bad := range []string{`not json`, `{"format":"other","version":1}`, `{"format":"knotia-account-export","version":99}`} {
		rec := doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", []byte(bad), carolToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad archive %q status=%d, want 400 (%s)", bad, rec.Code, rec.Body.String())
		}
	}

	// Import Alice's archive into Carol's account.
	rec = doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", exportedBody, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var imported struct {
		Account  map[string]any `json:"account"`
		Imported map[string]any `json:"imported"`
		Errors   []string       `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode import response: %v", err)
	}
	if imported.Account["handle"] != carolAcc["handle"] {
		t.Errorf("import must not overwrite username/handle: %v", imported.Account["handle"])
	}
	if imported.Account["display_name"] != "Alice Export" || imported.Account["bio"] != "portable bio" {
		t.Errorf("imported profile = %v / %v", imported.Account["display_name"], imported.Account["bio"])
	}
	imp := imported.Imported
	if imp["profile"] != true || imp["posts"].(float64) != 2 || imp["feeds"].(float64) != 1 || imp["timeline_views"].(float64) != 1 || imp["following"].(float64) != 1 {
		t.Errorf("import summary = %v (errors=%v)", imp, imported.Errors)
	}

	// Carol now owns the posts (with poll and original visibility) without
	// duplicating Alice's data.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+carolID+"/posts", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("carol posts: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var pollSeen, privateSeen bool
	for _, raw := range out["posts"].([]any) {
		p := raw.(map[string]any)
		if p["content"] == "exported public post" && p["poll"] != nil {
			pollSeen = true
		}
		if p["content"] == "exported private post" && p["visibility"] == "private" {
			privateSeen = true
		}
		if p["id"] == "" {
			t.Errorf("imported post id missing: %v", p)
		}
	}
	if !pollSeen || !privateSeen {
		t.Errorf("imported posts missing expected content/poll/visibility: %s", rec.Body.String())
	}
	// Original timestamps are preserved (clock in the test is fixed).
	firstPost := out["posts"].([]any)[0].(map[string]any)
	wantTime := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if created, _ := time.Parse(time.RFC3339Nano, firstPost["created_at"].(string)); !created.Equal(wantTime) {
		t.Errorf("imported created_at = %v, want %v", firstPost["created_at"], wantTime)
	}
	// Alice's own posts are untouched.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID+"/posts", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Errorf("alice posts after carol import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Carol got the saved timeline view and the feed subscription.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil, carolToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["views"].([]any)[0].(map[string]any)["name"] != "Export View" {
		t.Errorf("carol views: %s", rec.Body.String())
	}
	// Importing the same archive again skips duplicates.
	rec = doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", exportedBody, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("second import: status=%d", rec.Code)
	}
	var again struct {
		Imported map[string]any `json:"imported"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &again)
	if again.Imported["posts"].(float64) != 0 || again.Imported["posts_skipped"].(float64) != 2 || again.Imported["feeds_skipped"].(float64) != 1 || again.Imported["timeline_views_skipped"].(float64) != 1 || again.Imported["following_skipped"].(float64) != 1 {
		t.Errorf("second import summary = %v", again.Imported)
	}
}
