package api_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestAdvancedSearchFiltersAndOperators(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	create := func(token, content string, extra map[string]any) string {
		t.Helper()
		body := map[string]any{"content": content, "visibility": "public"}
		for k, v := range extra {
			body[k] = v
		}
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", body, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create post %q: status=%d body=%s", content, rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	search := func(query string, params ...string) (int, map[string]any) {
		t.Helper()
		path := "/api/v1/search?q=" + url.QueryEscape(query)
		for _, p := range params {
			path += "&" + p
		}
		rec, out := doJSON(t, h, http.MethodGet, path, nil)
		return rec.Code, out
	}
	postIDs := func(out map[string]any) []string {
		ids := make([]string, 0)
		for _, raw := range out["posts"].([]any) {
			ids = append(ids, raw.(map[string]any)["id"].(string))
		}
		return ids
	}
	expectCount := func(label, query string, want int, params ...string) map[string]any {
		t.Helper()
		code, out := search(query, params...)
		if code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%v", label, code, out)
		}
		if got := len(postIDs(out)); got != want {
			t.Errorf("%s: post count=%d, want %d (ids=%v)", label, got, want, postIDs(out))
		}
		return out
	}

	rootID := create(aliceToken, "needle root post", nil)
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+rootID+"/reply", map[string]any{
		"content": "needle reply from bob", "visibility": "public",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply: status=%d body=%s", rec.Code, rec.Body.String())
	}
	replyID := out["post"].(map[string]any)["id"].(string)
	imageID := create(aliceToken, "needle image post", map[string]any{
		"attachments": []map[string]any{{"url": "https://cdn.example/photo.png", "media_type": "image/png"}},
	})
	pollID := create(bobToken, "needle poll post", map[string]any{
		"poll": map[string]any{"options": []string{"yes", "no"}},
	})
	quoteID := create(aliceToken, "needle quote post", map[string]any{"quoted_post_id": rootID})
	create(aliceToken, "needle secret post", map[string]any{"content_warning": "spoiler"})

	// Base search returns all six posts and total count.
	code, out := search("needle")
	if code != http.StatusOK || len(postIDs(out)) != 6 || out["post_total"].(float64) != 6 {
		t.Fatalf("base search = %d %v", code, out)
	}
	// Limit truncates results but post_total keeps the full count.
	expectCount("limited", "needle", 2, "limit=2")
	code, out = search("needle", "limit=2")
	if out["post_total"].(float64) != 6 {
		t.Errorf("limited post_total = %v, want 6", out["post_total"])
	}

	// from: operator and from= parameter.
	expectCount("from alice", "needle from:alice", 4)
	out = expectCount("from bob", "needle from:bob", 2)
	if len(postIDs(out)) != 2 {
		t.Errorf("from bob ids = %v", postIDs(out))
	}
	expectCount("from full handle", "needle from:@bob@social.example", 2)
	expectCount("from param", "needle", 2, "from=bob")
	expectCount("from + text combined", "needle from:alice", 4, "from=alice")

	// has: filters.
	expectCount("has media", "needle has:media", 1)
	expectCount("has image", "has:image", 1)
	expectCount("has video", "needle has:video", 0)
	expectCount("has poll", "needle has:poll", 1)
	expectCount("has quote", "needle has:quote", 1)
	expectCount("has cw", "needle has:cw", 1)
	expectCount("has param", "needle", 1, "has=poll")
	expectCount("has comma params", "needle has:image", 1, "has=image,media")
	expectCount("has poll + from bob param", "needle", 1, "has=poll&from=bob")

	// is: filters.
	out = expectCount("is reply", "needle is:reply", 1)
	if ids := postIDs(out); len(ids) != 1 || ids[0] != replyID {
		t.Errorf("is:reply ids = %v, want %s", ids, replyID)
	}
	expectCount("is original", "needle is:original", 5)
	out = expectCount("is quote", "needle is:quote", 1)
	if ids := postIDs(out); len(ids) != 1 || ids[0] != quoteID {
		t.Errorf("is:quote ids = %v, want %s", ids, quoteID)
	}
	out = expectCount("operator-only poll", "has:poll", 1)
	if ids := postIDs(out); len(ids) != 1 || ids[0] != pollID {
		t.Errorf("has:poll ids = %v, want %s", ids, pollID)
	}
	out = expectCount("media id", "needle has:image", 1)
	if ids := postIDs(out); len(ids) != 1 || ids[0] != imageID {
		t.Errorf("has:image ids = %v, want %s", ids, imageID)
	}

	// Exclusion and quoted phrases.
	expectCount("exclude reply", "needle -reply", 5)
	expectCount("exclude term + from", "needle -poll from:alice", 4)
	expectCount("quoted phrase", "\"needle root\"", 1)
	expectCount("operator + phrase", "\"needle root\" from:alice", 1)
	expectCount("combined operators", "needle from:alice has:image is:original", 1)

	// Date filters (test server clock is 2026-12-22T12:00Z).
	expectCount("since same day", "needle", 6, "since=2026-12-22")
	expectCount("since next day", "needle", 0, "since=2026-12-23")
	expectCount("until previous day", "needle", 0, "until=2026-12-21")
	expectCount("until same day", "needle", 6, "until=2026-12-22")
	expectCount("since operator", "needle since:2026-12-23", 0)
	expectCount("until operator", "needle until:2026-12-22", 6)

	// Account search.
	code, out = search("bob")
	if code != http.StatusOK || out["account_count"].(float64) < 1 {
		t.Errorf("account search bob = %d %s", code, out)
	}
	foundBob := false
	for _, raw := range out["accounts"].([]any) {
		if raw.(map[string]any)["username"] == "bob" {
			foundBob = true
		}
	}
	if !foundBob {
		t.Errorf("account search did not find bob: %v", out["accounts"])
	}
	code, out = search("needle from:bob")
	if code != http.StatusOK || out["account_count"].(float64) != 1 {
		t.Errorf("from-account search = %d %v", code, out["account_count"])
	}
	parsed := out["parsed"].(map[string]any)
	if parsed["from"] != "bob" {
		t.Errorf("parsed.from = %v", parsed["from"])
	}

	// Protocol filter with a synthetic other-protocol post and sort order.
	oldTime := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	newTime := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	remote := &model.Post{
		ID: "nostr-needle", Author: model.Author{Protocol: model.ProtocolNostr, ID: "npub1test", Handle: "@nostruser@relay"},
		Content: "needle nostr sorted old", Visibility: model.VisibilityPublic, CreatedAt: oldTime,
		Source: model.Source{Protocol: model.ProtocolNostr, CanonicalObjectID: "nostr-needle", OriginalTimestamp: oldTime, ReceivedTimestamp: oldTime},
	}
	if err := st.CreatePost(remote); err != nil {
		t.Fatalf("add remote post: %v", err)
	}
	recentLocal := &model.Post{
		ID: "local-needle-new", Author: model.Author{Protocol: model.ProtocolKnotia, ID: "local-author", Handle: "@local@social.example"},
		Content: "needle local sorted new", Visibility: model.VisibilityPublic, CreatedAt: newTime,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "local-needle-new", OriginalTimestamp: newTime, ReceivedTimestamp: newTime},
	}
	if err := st.CreatePost(recentLocal); err != nil {
		t.Fatalf("add recent post: %v", err)
	}
	out = expectCount("protocol param", "needle", 1, "protocol=nostr")
	if ids := postIDs(out); ids[0] != "nostr-needle" {
		t.Errorf("protocol nostr ids = %v", ids)
	}
	expectCount("protocol operator", "needle protocol:nostr", 1)
	out = expectCount("sort oldest", "needle sorted", 2, "sort=oldest")
	if ids := postIDs(out); ids[0] != "nostr-needle" {
		t.Errorf("oldest first = %v, want nostr-needle", ids)
	}
	out = expectCount("sort latest", "needle sorted", 2, "sort=latest")
	if ids := postIDs(out); ids[0] != "local-needle-new" {
		t.Errorf("latest first = %v, want local-needle-new", ids)
	}
	out = expectCount("sort operator", "needle sorted sort:oldest", 2)
	if ids := postIDs(out); ids[0] != "nostr-needle" {
		t.Errorf("sort:oldest operator first = %v", ids)
	}
	code, out = search("needle from:bob has:poll", "sort=oldest")
	if code != http.StatusOK {
		t.Fatalf("combined parsed search: %d", code)
	}
	parsed = out["parsed"].(map[string]any)
	if parsed["from"] != "bob" || parsed["sort"] != "oldest" || len(parsed["has"].([]any)) != 1 || parsed["has"].([]any)[0] != "poll" {
		t.Errorf("parsed combined = %v", parsed)
	}
	if len(postIDs(out)) != 1 || postIDs(out)[0] != pollID {
		t.Errorf("combined search ids = %v", postIDs(out))
	}

	// Validation errors.
	for _, tc := range []struct {
		label  string
		query  string
		params []string
	}{
		{"unknown has", "needle has:nope", nil},
		{"unknown is", "needle is:nope", nil},
		{"bad since", "needle since:2026-13-99", nil},
		{"bad until param", "needle", []string{"until=not-a-date"}},
		{"empty from operator", "needle from:", nil},
		{"negated operator", "needle -has:media", nil},
		{"unknown protocol operator", "needle protocol:nope", nil},
		{"unknown protocol param", "needle", []string{"protocol=nope"}},
		{"bad sort param", "needle", []string{"sort=bogus"}},
		{"reversed range", "needle", []string{"since=2026-12-23", "until=2026-12-22"}},
		{"bad scope", "needle", []string{"scope=bogus"}},
		{"unknown has param", "needle", []string{"has=bogus"}},
	} {
		code, out := search(tc.query, tc.params...)
		if code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Errorf("%s: status=%d body=%v", tc.label, code, out)
		}
	}

	// Empty query with no filters stays empty (accounts not leaked).
	code, out = search("")
	if code != http.StatusOK || len(out["posts"].([]any)) != 0 || len(out["accounts"].([]any)) != 0 {
		t.Errorf("empty search = %d %v", code, out)
	}
}
