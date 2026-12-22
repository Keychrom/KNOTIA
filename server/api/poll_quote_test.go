package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestPollCreateVoteAndExpiry(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Invalid poll definitions are rejected.
	badPolls := []map[string]any{
		{"options": []string{"only one"}},
		{"options": []string{"a", "b", "c", "d", "e"}},
		{"options": []string{"a", "  "}},
		{"options": []string{"a", "A"}},
		{"options": []string{"a", "b"}, "expires_in": 30},
		{"options": []string{"a", "b"}, "expires_in": 31 * 24 * 3600},
	}
	for i, bp := range badPolls {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
			"content": "bad poll", "poll": bp,
		}, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad poll #%d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}

	// Poll-only post (no text) is allowed.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"poll": map[string]any{"options": []string{"Go", "Rust"}, "expires_in": 3600},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create poll: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	postID := post["id"].(string)
	poll := post["poll"].(map[string]any)
	opts := poll["options"].([]any)
	if len(opts) != 2 || opts[0].(map[string]any)["text"] != "Go" {
		t.Fatalf("poll options = %v", poll)
	}
	optGo := opts[0].(map[string]any)["id"].(string)
	optRust := opts[1].(map[string]any)["id"].(string)
	vp := post["viewer_poll"].(map[string]any)
	if vp["total_votes"].(float64) != 0 || vp["expired"] != false {
		t.Errorf("initial viewer_poll = %v", vp)
	}

	// Bob votes for Go.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_id": optGo,
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("vote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post = out["post"].(map[string]any)
	opts = post["poll"].(map[string]any)["options"].([]any)
	if opts[0].(map[string]any)["votes"].(float64) != 1 || opts[1].(map[string]any)["votes"].(float64) != 0 {
		t.Errorf("votes after bob = %v", opts)
	}
	vp = post["viewer_poll"].(map[string]any)
	if vp["total_votes"].(float64) != 1 || len(vp["my_votes"].([]any)) != 1 || vp["my_votes"].([]any)[0] != optGo {
		t.Errorf("bob viewer_poll = %v", vp)
	}

	// Voting twice is rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_id": optRust,
	}, bobToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "already_voted" {
		t.Errorf("double vote: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Single-choice poll rejects multiple selections.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_ids": []string{optGo, optRust},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("multi-select on single poll status=%d, want 400", rec.Code)
	}
	// Unknown option rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_id": "nope",
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown option status=%d, want 400", rec.Code)
	}

	// Alice sees aggregate results but no own votes yet.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("get poll: status=%d", rec.Code)
	}
	vp = out["viewer_poll"].(map[string]any)
	if vp["total_votes"].(float64) != 1 || vp["my_votes"] != nil {
		t.Errorf("alice viewer_poll = %v", vp)
	}

	// Alice votes for Rust; Bob got a poll_vote notification for Alice.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_ids": []string{optRust},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice vote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("notifications status=%d", rec.Code)
	}
	foundPollNotif := false
	for _, raw := range out["notifications"].([]any) {
		if raw.(map[string]any)["type"] == "poll_vote" {
			foundPollNotif = true
		}
	}
	if !foundPollNotif {
		t.Errorf("expected poll_vote notification: %s", rec.Body.String())
	}

	// Multiple-choice poll accepts multiple options.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "multi", "poll": map[string]any{"options": []string{"x", "y", "z"}, "multiple": true},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create multi poll: status=%d body=%s", rec.Code, rec.Body.String())
	}
	multiPost := out["post"].(map[string]any)
	multiID := multiPost["id"].(string)
	multiOpts := multiPost["poll"].(map[string]any)["options"].([]any)
	idX := multiOpts[0].(map[string]any)["id"].(string)
	idY := multiOpts[1].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+multiID+"/poll/vote", map[string]any{
		"option_ids": []string{idX, idY},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("multi vote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	mopts := out["post"].(map[string]any)["poll"].(map[string]any)["options"].([]any)
	if mopts[0].(map[string]any)["votes"].(float64) != 1 || mopts[1].(map[string]any)["votes"].(float64) != 1 || mopts[2].(map[string]any)["votes"].(float64) != 0 {
		t.Errorf("multi poll votes = %v", mopts)
	}

	// Expired polls reject votes.
	stored, err := st.GetPost(multiID)
	if err != nil {
		t.Fatalf("get stored poll: %v", err)
	}
	stored.Poll.ExpiresAt = nil
	past := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	stored.Poll.ExpiresAt = &past
	if err := st.SavePost(stored); err != nil {
		t.Fatalf("SavePost: %v", err)
	}
	_, carolToken, _ := registerAccount(t, h, "carol")
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+multiID+"/poll/vote", map[string]any{
		"option_id": idX,
	}, carolToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "poll_closed" {
		t.Errorf("closed poll vote: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPollEditAndClose(t *testing.T) {
	h, _ := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Original poll", "poll": map[string]any{"options": []string{"A", "B"}},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create poll: status=%d body=%s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)

	// Edit poll options before any votes.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "Edited poll",
		"poll":    map[string]any{"options": []string{"Go", "Rust", "Zig"}, "multiple": true, "expires_in": 3600},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit poll: status=%d body=%s", rec.Code, rec.Body.String())
	}
	edited := out["post"].(map[string]any)
	poll := edited["poll"].(map[string]any)
	opts := poll["options"].([]any)
	if edited["content"] != "Edited poll" || len(opts) != 3 || opts[0].(map[string]any)["text"] != "Go" || poll["multiple"] != true || poll["expires_at"] == nil {
		t.Fatalf("edited poll = %v", edited)
	}
	optGo := opts[0].(map[string]any)["id"].(string)

	// After a vote, changing options is rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_id": optGo,
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("vote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "Edited poll",
		"poll":    map[string]any{"options": []string{"X", "Y"}},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("edit poll after votes status=%d, want 400", rec.Code)
	}

	// The author can close the poll; voting afterwards returns poll_closed.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "Edited poll",
		"poll":    map[string]any{"close": true},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("close poll: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if vp := out["post"].(map[string]any)["viewer_poll"].(map[string]any); vp["expired"] != true {
		t.Errorf("viewer_poll after close = %v", vp)
	}
	_, carolToken, _ := registerAccount(t, h, "carol")
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/poll/vote", map[string]any{
		"option_id": optGo,
	}, carolToken)
	if rec.Code != http.StatusConflict || errorCode(t, out) != "poll_closed" {
		t.Errorf("vote after close: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Adding a poll to an existing post with no poll is allowed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "No poll yet"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("plain post: status=%d", rec.Code)
	}
	plainID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+plainID, map[string]any{
		"content": "Now with poll",
		"poll":    map[string]any{"options": []string{"Yes", "No"}},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("add poll via edit: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["post"].(map[string]any)["poll"] == nil {
		t.Errorf("poll not added: %s", rec.Body.String())
	}
}

func TestQuotePosts(t *testing.T) {
	h, _ := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Original post", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create original: status=%d", rec.Code)
	}
	origID := out["post"].(map[string]any)["id"].(string)

	// Quote with comment.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "My take", "visibility": "public", "quoted_post_id": origID,
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("quote post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	qp := out["post"].(map[string]any)
	if qp["quoted_post_id"] != origID {
		t.Errorf("quoted_post_id = %v", qp["quoted_post_id"])
	}
	quoted, _ := qp["quoted_post"].(map[string]any)
	if quoted == nil || quoted["content"] != "Original post" || quoted["author"].(map[string]any)["local_account_id"] == "" {
		t.Errorf("quoted_post = %v", qp["quoted_post"])
	}

	// Quote-only post (empty content) is allowed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "", "quoted_post_id": origID,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("quote-only post: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Quoting a missing post fails.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "x", "quoted_post_id": "urn:knotia:post:missing",
	}, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("quote missing status=%d, want 404", rec.Code)
	}

	// Quoting a followers-only post clamps the quote's visibility.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Followers only", "visibility": "followers",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create followers post: status=%d", rec.Code)
	}
	followersID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "public quote of followers post", "visibility": "public", "quoted_post_id": followersID,
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("quote followers post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if vis := out["post"].(map[string]any)["visibility"]; vis != string(model.VisibilityFollowers) {
		t.Errorf("quote visibility = %v, want followers", vis)
	}

	// Quote-of-quote chains embed recursively.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "Quoting the quote", "quoted_post_id": qp["id"],
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("quote of quote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	qoq := out["post"].(map[string]any)
	firstLevel, _ := qoq["quoted_post"].(map[string]any)
	if firstLevel == nil {
		t.Fatalf("quote-of-quote missing quoted_post: %s", rec.Body.String())
	}
	secondLevel, _ := firstLevel["quoted_post"].(map[string]any)
	if firstLevel["id"] != qp["id"] || secondLevel == nil || secondLevel["id"] != origID {
		t.Errorf("quote chain = first %v second %v", firstLevel["id"], secondLevel)
	}
}

func TestMediaVideoAndAudioUpload(t *testing.T) {
	h, _, _ := newTestHandlerWithMedia(t)
	_, token, _ := registerAccount(t, h, "alice")

	mp4 := append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}, bytes.Repeat([]byte{0}, 32)...)
	rec := uploadFile(t, h, token, "clip.mp4", mp4)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload mp4: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var uploaded struct {
		Media map[string]any `json:"media"`
		URL   string         `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if uploaded.Media["content_type"] != "video/mp4" || uploaded.URL == "" {
		t.Fatalf("mp4 upload response = %s", rec.Body.String())
	}
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "video post",
		"attachments": []map[string]any{{"url": uploaded.URL, "description": "demo clip"}},
	}, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post with video: status=%d body=%s", rec.Code, rec.Body.String())
	}
	atts := out["post"].(map[string]any)["attachments"].([]any)
	if atts[0].(map[string]any)["media_type"] != "video/mp4" {
		t.Errorf("video attachment = %v", atts[0])
	}

	webm := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Repeat([]byte{0}, 32)...)
	if rec := uploadFile(t, h, token, "clip.webm", webm); rec.Code != http.StatusCreated {
		t.Errorf("upload webm status=%d body=%s", rec.Code, rec.Body.String())
	}
	mp3 := append([]byte("ID3"), bytes.Repeat([]byte{0}, 32)...)
	rec = uploadFile(t, h, token, "sound.mp3", mp3)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload mp3 status=%d body=%s", rec.Code, rec.Body.String())
	}
	var audioUpload struct {
		Media map[string]any `json:"media"`
		URL   string         `json:"url"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &audioUpload)
	if audioUpload.Media["content_type"] != "audio/mpeg" {
		t.Errorf("mp3 content_type = %v", audioUpload.Media["content_type"])
	}
}
