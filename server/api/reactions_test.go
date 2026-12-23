package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestReactionPlatformBreakdownViewerStateAndToggle(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "platform likes", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)

	// Bob likes the post; viewer state and KNOTIA bucket are populated.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/like", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("like: %d %s", rec.Code, rec.Body.String())
	}
	summary := out["summary"].(map[string]any)
	if summary["viewer_liked"] != true || summary["likes"].(float64) != 1 {
		t.Fatalf("like summary = %v", summary)
	}
	byProto := summary["by_protocol"].(map[string]any)
	knotia := byProto["knotia"].(map[string]any)
	if knotia["likes"].(float64) != 1 {
		t.Fatalf("knotia bucket = %v", knotia)
	}

	// GET post shows viewer state to Bob but not to Alice.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil, bobToken)
	if rec.Code != http.StatusOK || out["reactions"].(map[string]any)["viewer_liked"] != true {
		t.Fatalf("GET post as bob = %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil, aliceToken)
	if rec.Code != http.StatusOK || out["reactions"].(map[string]any)["viewer_liked"] == true {
		t.Fatalf("GET post as alice = %s", rec.Body.String())
	}

	// Remote ActivityPub like and a custom emoji reaction from Concrnt are
	// attributed to their own platforms.
	remoteAP := model.Author{Protocol: model.ProtocolActivityPub, ID: "https://remote.example/users/x", Handle: "@x@remote.example"}
	if _, created := st.AddReaction(&model.Reaction{
		ID: "reaction-ap-like", PostID: postID, Actor: remoteAP, Kind: model.ReactionKindLike,
		Protocol: model.ProtocolActivityPub, CreatedAt: time.Now().UTC(),
	}); !created {
		t.Fatalf("add remote AP like failed")
	}
	remoteConcrnt := model.Author{Protocol: model.ProtocolConcrnt, ID: "con1carol", Handle: "@carol"}
	if _, created := st.AddReaction(&model.Reaction{
		ID: "reaction-concrnt-emoji", PostID: postID, Actor: remoteConcrnt,
		Kind: model.ReactionKindEmoji, Emoji: "blobcat", EmojiURL: "https://cdn.example/blobcat.png",
		OriginalKind: "emoji:blobcat", Protocol: model.ProtocolConcrnt, CreatedAt: time.Now().UTC(),
	}); !created {
		t.Fatalf("add remote Concrnt reaction failed")
	}

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET post: %d", rec.Code)
	}
	reactions := out["reactions"].(map[string]any)
	byProto = reactions["by_protocol"].(map[string]any)
	if byProto["knotia"].(map[string]any)["likes"].(float64) != 1 {
		t.Errorf("knotia bucket = %v", byProto["knotia"])
	}
	if byProto["activitypub"].(map[string]any)["likes"].(float64) != 1 {
		t.Errorf("activitypub bucket = %v", byProto["activitypub"])
	}
	concrntEmojis := byProto["concrnt"].(map[string]any)["emojis"].(map[string]any)
	if concrntEmojis["blobcat"].(float64) != 1 {
		t.Errorf("concrnt emojis = %v", concrntEmojis)
	}
	if reactions["emoji_urls"].(map[string]any)["blobcat"] != "https://cdn.example/blobcat.png" {
		t.Errorf("emoji_urls = %v", reactions["emoji_urls"])
	}
	if reactions["likes"].(float64) != 2 {
		t.Errorf("total likes = %v, want 2", reactions["likes"])
	}

	// Pressing like again removes Bob's KNOTIA like; second removal is a no-op.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/like", nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unlike: %d %s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	if summary["viewer_liked"] == true || summary["likes"].(float64) != 1 {
		t.Errorf("after unlike summary = %v", summary)
	}
	if _, ok := summary["by_protocol"].(map[string]any)["knotia"]; ok {
		t.Errorf("knotia bucket should be gone, got %v", summary["by_protocol"])
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/like", nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] == true {
		t.Errorf("second unlike: %d %s", rec.Code, rec.Body.String())
	}

	// Emoji reaction toggle records viewer_emojis and removes with DELETE.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": "🔥"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react: %d %s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	viewerEmojis, _ := summary["viewer_emojis"].([]any)
	if len(viewerEmojis) != 1 || viewerEmojis[0] != "🔥" {
		t.Errorf("viewer_emojis = %v", summary["viewer_emojis"])
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/react?emoji=%F0%9F%94%A5", nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unreact: %d %s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	if _, ok := summary["emojis"].(map[string]any)["🔥"]; ok {
		t.Errorf("emoji reaction not removed: %v", summary["emojis"])
	}
	if summary["by_protocol"].(map[string]any)["knotia"] != nil {
		t.Errorf("knotia bucket should be absent after removals: %v", summary["by_protocol"])
	}

	// Repost toggles viewer_reposted and can be removed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/repost", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("repost: %d %s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	if summary["viewer_reposted"] != true || summary["reposts"].(float64) != 1 {
		t.Errorf("after repost summary = %v", summary)
	}
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID+"/repost", nil, bobToken)
	if rec.Code != http.StatusOK || out["removed"] != true {
		t.Fatalf("unrepost: %d %s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	if summary["viewer_reposted"] == true || summary["reposts"].(float64) != 0 {
		t.Errorf("after unrepost summary = %v", summary)
	}

	// Ensure Bob's ID is usable (sanity check for auth token).
	if bobID == "" {
		t.Errorf("missing bob id")
	}
}
