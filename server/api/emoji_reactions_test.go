package api_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestCustomEmojiReactions(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "admin")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "react here"}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postID, _ := out["post"].(map[string]any)["id"].(string)

	// Catalog with one enabled and one disabled emoji.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "knotia", "url": "https://cdn.example/knotia.png", "category": "brand",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create emoji: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "hidden", "url": "https://cdn.example/hidden.png", "enabled": false,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create disabled emoji: %d %s", rec.Code, rec.Body.String())
	}

	// React with the canonical :shortcode: token.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": ":knotia:"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react custom: %d %s", rec.Code, rec.Body.String())
	}
	reaction, _ := out["reaction"].(map[string]any)
	if reaction["emoji"] != ":knotia:" || reaction["emoji_url"] != "https://cdn.example/knotia.png" {
		t.Fatalf("reaction record = %v", reaction)
	}
	summary, _ := out["summary"].(map[string]any)
	emojis, _ := summary["emojis"].(map[string]any)
	if emojis[":knotia:"].(float64) != 1 {
		t.Fatalf("summary emojis = %v", emojis)
	}
	urls, _ := summary["emoji_urls"].(map[string]any)
	if urls[":knotia:"] != "https://cdn.example/knotia.png" {
		t.Fatalf("summary emoji_urls = %v", urls)
	}
	viewer, _ := summary["viewer_emojis"].([]any)
	if len(viewer) != 1 || viewer[0] != ":knotia:" {
		t.Fatalf("viewer_emojis = %v", summary["viewer_emojis"])
	}

	// Bare shortcode resolves to the same canonical reaction (idempotent).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": "knotia"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react bare shortcode: %d %s", rec.Code, rec.Body.String())
	}
	summary, _ = out["summary"].(map[string]any)
	emojis, _ = summary["emojis"].(map[string]any)
	if len(emojis) != 1 || emojis[":knotia:"].(float64) != 1 {
		t.Fatalf("duplicate custom reaction not deduped: %v", emojis)
	}

	// Unknown, disabled, and empty emoji are rejected.
	for _, emoji := range []string{":hidden:", ":unknown:", ""} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": emoji}, bobToken)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid custom reaction %q: status=%d body=%s", emoji, rec.Code, rec.Body.String())
		}
	}

	// Remove with canonical token.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/react?emoji="+url.QueryEscape(":knotia:"), nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unreact custom: %d %s", rec.Code, rec.Body.String())
	}
	summary, _ = out["summary"].(map[string]any)
	if lenSummaryEmojis(summary) != 0 {
		t.Fatalf("summary after unreact = %v", summary["emojis"])
	}

	// React again, then remove using the bare shortcode (resolved to canonical).
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": ":knotia:"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react again: %d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/react?emoji=knotia", nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unreact bare: %d %s", rec.Code, rec.Body.String())
	}
	summary, _ = out["summary"].(map[string]any)
	if lenSummaryEmojis(summary) != 0 {
		t.Fatalf("summary after bare unreact = %v", summary["emojis"])
	}

	// Disabling the emoji after a reaction keeps the stored URL visible.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": ":knotia:"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react before disable: %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/emojis/knotia", map[string]any{"enabled": false}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable emoji: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("get post: %d", rec.Code)
	}
	reactions, _ := out["reactions"].(map[string]any)
	urls, _ = reactions["emoji_urls"].(map[string]any)
	if urls[":knotia:"] != "https://cdn.example/knotia.png" {
		t.Fatalf("emoji_urls after disable = %v", urls)
	}
}

func lenSummaryEmojis(summary map[string]any) int {
	emojis, _ := summary["emojis"].(map[string]any)
	return len(emojis)
}
