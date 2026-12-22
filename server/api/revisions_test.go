package api_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestPostEditHistory(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "version one", "visibility": "public",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)

	// First edit records the original content.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "version two",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit #1: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Second edit records version two.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "version three", "content_warning": "spoilers",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit #2: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// A no-op edit (same content/CW/attachments) should not add a revision.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content": "version three", "content_warning": "spoilers",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-op edit: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Public post history is readable without authentication, newest first.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID+"/revisions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("revisions: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["count"].(float64) != 2 {
		t.Fatalf("revision count = %v, want 2 (%s)", out["count"], rec.Body.String())
	}
	revs := out["revisions"].([]any)
	latest := revs[0].(map[string]any)
	original := revs[1].(map[string]any)
	if latest["content"] != "version two" || original["content"] != "version one" {
		t.Errorf("revision contents = %v / %v, want version two / version one", latest["content"], original["content"])
	}
	if latest["post_id"] != postID || latest["id"] == "" {
		t.Errorf("revision metadata = %v", latest)
	}

	// Non-public posts require the owner.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "private v1", "visibility": "private",
	}, aliceToken)
	privateID := out["post"].(map[string]any)["id"].(string)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create private post: status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+privateID, map[string]any{"content": "private v2"}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit private: status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+privateID+"/revisions", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated private revisions status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+privateID+"/revisions", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign private revisions status=%d, want 403", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+privateID+"/revisions", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("owner private revisions: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Revisions survive a state snapshot round-trip.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	reloadedRevs := reloaded.ListPostRevisions(postID)
	if len(reloadedRevs) != 2 || reloadedRevs[0].Content != "version two" {
		t.Errorf("reloaded revisions = %+v", reloadedRevs)
	}
}
