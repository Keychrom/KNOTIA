package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteAccountHandover(t *testing.T) {
	// Source instance with an account, a post and a DM to a peer that will
	// not exist on the destination.
	sourceHandler, _ := newTestHandler(t)
	srcAliceID, srcAliceToken, _ := registerAccount(t, sourceHandler, "alice")
	_, _, srcBobAcc := registerAccount(t, sourceHandler, "bob")
	bobHandle := srcBobAcc["handle"].(string)

	rec, out := doJSON(t, sourceHandler, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "handover post", "visibility": "public",
	}, srcAliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("source create post: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, sourceHandler, http.MethodPost, "/api/v1/dm/conversations", map[string]any{
		"participants": []string{bobHandle},
	}, srcAliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("source create dm: %d %s", rec.Code, rec.Body.String())
	}
	convID := out["conversation"].(map[string]any)["id"].(string)
	rec, _ = doJSON(t, sourceHandler, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{
		"content": "hello bob",
	}, srcAliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("source dm message: %d", rec.Code)
	}
	source := httptest.NewServer(sourceHandler)
	defer source.Close()
	_ = srcAliceID

	destHandler, _ := newTestHandler(t)
	_, destToken, _ := registerAccount(t, destHandler, "alice2")

	// Private/loopback hosts are blocked by default.
	t.Setenv("KNOTIA_HANDOVER_ALLOW_PRIVATE", "0")
	rec, out = doJSON(t, destHandler, http.MethodPost, "/api/v1/accounts/me/import/remote", map[string]any{
		"source_url": source.URL, "token": srcAliceToken,
	}, destToken)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blocked private source: %d %s", rec.Code, rec.Body.String())
	}

	// Allow loopback for this test, then verify token failure and success.
	t.Setenv("KNOTIA_HANDOVER_ALLOW_PRIVATE", "1")
	rec, out = doJSON(t, destHandler, http.MethodPost, "/api/v1/accounts/me/import/remote", map[string]any{
		"source_url": source.URL, "token": "wrong-token",
	}, destToken)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "source_auth_failed" {
		t.Fatalf("wrong source token: %d %s", rec.Code, rec.Body.String())
	}

	// Full export URL is also accepted as source_url.
	rec, out = doJSON(t, destHandler, http.MethodPost, "/api/v1/accounts/me/import/remote", map[string]any{
		"source_url": source.URL + "/api/v1/accounts/me/export", "token": srcAliceToken,
	}, destToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("remote handover: %d %s", rec.Code, rec.Body.String())
	}
	if out["source_url"] != source.URL {
		t.Errorf("source_url = %v, want %s", out["source_url"], source.URL)
	}
	imported := out["imported"].(map[string]any)
	if imported["posts"].(float64) != 1 {
		t.Errorf("imported posts = %v, want 1", imported["posts"])
	}
	if imported["dm_conversations"].(float64) != 0 {
		t.Errorf("imported DM conversations = %v, want 0 (missing peer)", imported["dm_conversations"])
	}
	unmatched, _ := out["dm_unmatched_peers"].([]any)
	if len(unmatched) != 1 || unmatched[0] != bobHandle {
		t.Errorf("dm_unmatched_peers = %v, want [%s]", out["dm_unmatched_peers"], bobHandle)
	}
	// The native post now exists on the destination timeline.
	rec, out = doJSON(t, destHandler, http.MethodGet, "/api/v1/timeline?scope=local", nil, destToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("destination timeline: %d", rec.Code)
	}
	found := false
	for _, raw := range out["posts"].([]any) {
		if raw.(map[string]any)["content"] == "handover post" {
			found = true
		}
	}
	if !found {
		t.Errorf("handover post missing from destination timeline")
	}
}
