package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestContentWarningCreateReplyEditAndDraft(t *testing.T) {
	h, _ := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Create a post with a trimmed content warning.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "本文です", "content_warning": "  ネタバレ注意  ", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create CW post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	postID := post["id"].(string)
	if post["content_warning"] != "ネタバレ注意" {
		t.Errorf("content_warning = %v, want trimmed value", post["content_warning"])
	}

	// Timeline exposes the content warning.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("timeline: %d", rec.Code)
	}
	foundCW := false
	for _, raw := range out["posts"].([]any) {
		p := raw.(map[string]any)
		if p["id"] == postID && p["content_warning"] == "ネタバレ注意" {
			foundCW = true
		}
	}
	if !foundCW {
		t.Errorf("timeline post missing content_warning: %s", rec.Body.String())
	}

	// Limits: 300 runes allowed, 301 rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "cw max", "content_warning": strings.Repeat("あ", 300), "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Errorf("300-rune CW status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "cw too long", "content_warning": strings.Repeat("あ", 301), "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("301-rune CW status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Replies accept content_warning as well.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"content": "返信です", "content_warning": "  返信のネタバレ  ", "visibility": "public",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply with CW: status=%d body=%s", rec.Code, rec.Body.String())
	}
	reply := out["post"].(map[string]any)
	if reply["content_warning"] != "返信のネタバレ" {
		t.Errorf("reply content_warning = %v", reply["content_warning"])
	}
	replyID := reply["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"content": "too long", "content_warning": strings.Repeat("い", 301), "visibility": "public",
	}, bobToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("reply too-long CW status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/posts/"+replyID, nil); rec.Code != http.StatusOK || out["content_warning"] != "返信のネタバレ" {
		t.Errorf("reply GET content_warning = %v", out["content_warning"])
	}

	// Editing updates the CW, records the previous CW in revisions and can clear it.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "本文です", "content_warning": "新しい警告", "attachments": []any{},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit CW: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["post"].(map[string]any)["content_warning"] != "新しい警告" {
		t.Errorf("edited content_warning = %v", out["post"].(map[string]any)["content_warning"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID+"/revisions", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) < 1 {
		t.Fatalf("revisions: status=%d body=%s", rec.Code, rec.Body.String())
	}
	firstRev := out["revisions"].([]any)[0].(map[string]any)
	if firstRev["content_warning"] != "ネタバレ注意" {
		t.Errorf("revision content_warning = %v", firstRev["content_warning"])
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "本文です", "content_warning": "", "attachments": []any{},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear CW: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if cw, _ := out["post"].(map[string]any)["content_warning"].(string); cw != "" {
		t.Errorf("cleared content_warning = %q", cw)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "本文です", "content_warning": strings.Repeat("う", 301), "attachments": []any{},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("edit too-long CW status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Drafts validate and preserve content_warning.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "下書き本文", "content_warning": " 下書きCW ", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("draft with CW: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["draft"].(map[string]any)["content_warning"] != "下書きCW" {
		t.Errorf("draft content_warning = %v", out["draft"].(map[string]any)["content_warning"])
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "bad draft", "content_warning": strings.Repeat("え", 301), "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("draft too-long CW status=%d body=%s", rec.Code, rec.Body.String())
	}
}
