package api_test

import (
	"net/http"
	"testing"
)

func TestPostCrosspostsRegistrationAndDeleteResults(t *testing.T) {
	h, _ := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "crossposted post", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)

	// Auth required.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID+"/crossposts", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list status=%d, want 401", rec.Code)
	}
	// Non-owner rejected.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID+"/crossposts", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-owner list status=%d, want 403", rec.Code)
	}
	// Invalid protocol rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/crossposts", map[string]any{
		"protocol": "atproto", "remote_id": "x",
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid protocol status=%d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	cases := []map[string]any{
		{"protocol": "nostr", "remote_id": "event-1", "target": "personal:pubkey"},
		{"protocol": "concrnt", "remote_id": "cckv://con1x/posts/p1", "target": "cckv://server/communities/c1"},
		{"protocol": "matrix", "remote_id": "$ev1", "target": "!room:test"},
	}
	for i, body := range cases {
		rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/crossposts", body, aliceToken)
		if rec.Code != http.StatusCreated || out["created"] != true {
			t.Fatalf("register crosspost %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	// Duplicate registration returns existing without creating another.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/crossposts", cases[0], aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate register: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID+"/crossposts", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Fatalf("list crossposts: %d %s", rec.Code, rec.Body.String())
	}
	// Delete with results returns 200 and JSON.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"?results=1", nil, aliceToken)
	if rec.Code != http.StatusOK || out["deleted"] != true || out["post_id"] != postID {
		t.Fatalf("delete with results: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := out["deliveries"].([]any); !ok {
		t.Errorf("delete results missing deliveries array: %s", rec.Body.String())
	}
	// Default delete still returns 204 for compatibility.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "second", "visibility": "public"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create second: %d", rec.Code)
	}
	secondID := out["post"].(map[string]any)["id"].(string)
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+secondID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("default delete status=%d, want 204", rec.Code)
	}
}
