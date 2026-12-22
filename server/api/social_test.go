package api_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestThreadsFollowsAndActorPosts(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	bobHandle := bobAcc["handle"].(string)

	createPost := func(token, content string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
			"content": content, "visibility": "public",
		}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	reply := func(token, parentID, content string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+parentID+"/reply", map[string]any{
			"content": content, "visibility": "public",
		}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("reply: status=%d body=%s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}

	rootID := createPost(aliceToken, "thread root")
	reply1 := reply(bobToken, rootID, "reply one")
	reply2 := reply(aliceToken, reply1, "reply two")
	sibling := reply(bobToken, rootID, "sibling reply")

	// Thread from root.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/posts/"+rootID+"/thread", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("thread root: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["post"].(map[string]any)["id"] != rootID || len(out["ancestors"].([]any)) != 0 || out["count"].(float64) != 3 {
		t.Fatalf("thread root response = %s", rec.Body.String())
	}
	replies := out["replies"].([]any)
	gotIDs := []string{}
	gotDepth := []float64{}
	for _, raw := range replies {
		rv := raw.(map[string]any)
		gotIDs = append(gotIDs, rv["post"].(map[string]any)["id"].(string))
		gotDepth = append(gotDepth, rv["depth"].(float64))
	}
	if gotIDs[0] != reply1 || gotIDs[1] != reply2 || gotIDs[2] != sibling {
		t.Errorf("thread order = %v, want %v", gotIDs, []string{reply1, reply2, sibling})
	}
	if gotDepth[0] != 1 || gotDepth[1] != 2 || gotDepth[2] != 1 {
		t.Errorf("thread depths = %v, want [1 2 1]", gotDepth)
	}

	// Thread from a nested reply has ancestors.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+reply1+"/thread", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("thread reply: status=%d body=%s", rec.Code, rec.Body.String())
	}
	anc := out["ancestors"].([]any)
	if len(anc) != 1 || anc[0].(map[string]any)["id"] != rootID {
		t.Errorf("ancestors = %v", anc)
	}
	if out["count"].(float64) != 1 || out["replies"].([]any)[0].(map[string]any)["post"].(map[string]any)["id"] != reply2 {
		t.Errorf("reply thread descendants = %s", rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/missing/thread", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing thread status=%d, want 404", rec.Code)
	}

	// Follow lists and unfollow.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + bobHandle}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%s", rec.Code, rec.Body.String())
	}
	followID := out["follow"].(map[string]any)["id"].(string)
	// Account view exposes follow state to the viewer who follows it.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil, aliceToken)
	if rec.Code != http.StatusOK || out["is_following"] != true || out["follow_id"] != followID {
		t.Errorf("bob account as alice = %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil, bobToken)
	if rec.Code != http.StatusOK || out["is_following"] == true {
		t.Errorf("bob account as bob should not be following self: %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/following", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["following"].([]any)[0].(map[string]any)["id"] != followID {
		t.Errorf("alice following: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/followers", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["followers"].([]any)[0].(map[string]any)["follower"].(map[string]any)["id"] != aliceID {
		t.Errorf("bob followers: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Unauthenticated follow lists rejected.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/following", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated following status=%d, want 401", rec.Code)
	}
	// Another account cannot delete Alice's follow edge.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/follows/"+followID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign unfollow status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/follows/"+followID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unfollow status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil, aliceToken)
	if out["is_following"] == true || out["follow_id"] != nil {
		t.Errorf("follow state not cleared: %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/following", nil, aliceToken)
	if out["count"].(float64) != 0 {
		t.Errorf("following after unfollow = %s", rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/follows/"+followID, nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("second unfollow status=%d, want 404", rec.Code)
	}

	// Actor posts for a local account and for a remote actor.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/actors/posts?protocol=knotia&local_account_id="+url.QueryEscape(bobID), nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("bob actor posts: status=%d body=%s", rec.Code, rec.Body.String())
	}
	remoteAuthor := model.Author{Protocol: model.ProtocolNostr, ID: "npub1remote", Handle: "npub1remote", DisplayName: "Remote"}
	remotePostID := model.NewID("post")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if err := st.CreatePost(&model.Post{
		ID: remotePostID, Author: remoteAuthor, Content: "remote actor post",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolNostr, CanonicalObjectID: remotePostID, SourceObjectID: "evt-remote", OriginalTimestamp: now, ReceivedTimestamp: now},
	}); err != nil {
		t.Fatalf("seed remote: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/actors/posts?protocol=nostr&id=npub1remote", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || !containsAny(mustJSON(out["posts"]), "remote actor post") {
		t.Errorf("remote actor posts: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["is_following"] != false {
		t.Errorf("remote is_following = %v", out["is_following"])
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/actors/posts", nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty actor query status=%d, want 400", rec.Code)
	}
}
