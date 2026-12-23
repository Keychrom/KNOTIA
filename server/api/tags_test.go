package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestTagTimelineAndProfileHeaderPinned(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	post := func(token, content string, tags []map[string]any) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
			"content": content, "visibility": "public", "tags": tags,
		}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("post: %d %s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	p1 := post(aliceToken, "first #knotia #go", []map[string]any{
		{"type": "hashtag", "name": "#knotia"}, {"type": "hashtag", "name": "#go"},
	})
	p2 := post(bobToken, "second #KNOTIA #fediverse", []map[string]any{
		{"type": "hashtag", "name": "#KNOTIA"}, {"type": "hashtag", "name": "#fediverse"},
	})
	if _, created := st.AddReaction(&model.Reaction{
		ID: "r1", PostID: p1, Actor: model.Author{Protocol: model.ProtocolActivityPub, ID: "https://r.example/u"},
		Kind: model.ReactionKindLike, Protocol: model.ProtocolActivityPub, CreatedAt: time.Now().UTC(),
	}); !created {
		t.Fatalf("add reaction failed")
	}

	// Latest tag page.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/tags/%23knotia", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("tag latest: %d %s", rec.Code, rec.Body.String())
	}
	if out["tag"] != "#knotia" || out["total"].(float64) != 2 || out["count"].(float64) != 2 {
		t.Errorf("tag response = %s", rec.Body.String())
	}
	posts := out["posts"].([]any)
	foundP1, foundP2 := false, false
	for _, raw := range posts {
		id := raw.(map[string]any)["id"]
		if id == p1 {
			foundP1 = true
		}
		if id == p2 {
			foundP2 = true
		}
	}
	if !foundP1 || !foundP2 {
		t.Errorf("latest posts = %v, want both %s and %s", posts, p1, p2)
	}
	protocols := out["protocol_counts"].(map[string]any)
	if protocols["knotia"].(float64) != 2 {
		t.Errorf("protocol counts = %v", protocols)
	}
	related := out["related_tags"].([]any)
	if len(related) != 2 {
		t.Errorf("related tags = %v", related)
	}
	// Popular order puts the liked post first.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/tags/knotia?sort=popular", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("tag popular: %d", rec.Code)
	}
	posts = out["posts"].([]any)
	if posts[0].(map[string]any)["id"] != p1 {
		t.Errorf("popular first = %v, want %s", posts[0].(map[string]any)["id"], p1)
	}
	// Empty tag rejected.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/tags/%23", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty tag status = %d, want 400", rec.Code)
	}

	// Profile header URL and pinned post.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{
		"header_url": "https://cdn.example/header.jpg",
	}, aliceToken)
	if rec.Code != http.StatusOK || out["header_url"] != "https://cdn.example/header.jpg" {
		t.Fatalf("update header: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/pinned-post", map[string]any{"post_id": p1}, aliceToken)
	if rec.Code != http.StatusOK || out["pinned_post_id"] != p1 {
		t.Fatalf("pin post: %d %s", rec.Code, rec.Body.String())
	}
	// Cannot pin another account's post.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/pinned-post", map[string]any{"post_id": p2}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("pin foreign post status = %d, want 400", rec.Code)
	}
	// Account view exposes header and pinned fields.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID, nil)
	if rec.Code != http.StatusOK || out["header_url"] != "https://cdn.example/header.jpg" || out["pinned_post_id"] != p1 {
		t.Errorf("account view = %s", rec.Body.String())
	}
	// Unpin.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/pinned-post", map[string]any{"post_id": ""}, aliceToken)
	if rec.Code != http.StatusOK || out["pinned_post_id"] != nil {
		t.Errorf("unpin = %d %s", rec.Code, rec.Body.String())
	}
}
