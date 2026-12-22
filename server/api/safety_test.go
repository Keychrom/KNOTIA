package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func containsAny(raw string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(raw, sub) {
			return true
		}
	}
	return false
}

func TestMuteBlockAndBookmark(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, aliceAcc := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	carolID, carolToken, carolAcc := registerAccount(t, h, "carol")
	_ = aliceID
	aliceHandle := aliceAcc["handle"].(string)
	bobHandle := bobAcc["handle"].(string)
	carolHandle := carolAcc["handle"].(string)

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
	alicePost := createPost(aliceToken, "alice public post")
	bobPost := createPost(bobToken, "bob public post")
	carolPost := createPost(carolToken, "carol public post")
	createPost(carolToken, "this has a SPOILER inside")

	// Bob likes Alice's post -> Alice gets a follow-like notification.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+alicePost+"/like", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob like: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("alice notifications before mute: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// ---- Mutes: account ----
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"target": bobHandle}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mute bob: status=%d body=%s", rec.Code, rec.Body.String())
	}
	bobMuteID := out["mute"].(map[string]any)["id"].(string)
	if out["created"] != true || out["mute"].(map[string]any)["kind"] != model.MuteKindAccount {
		t.Errorf("mute response = %v", out)
	}
	// Idempotent duplicate.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"target": bobHandle}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate mute: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Cannot mute self / invalid keyword / unauthenticated.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"target": aliceHandle}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("self mute status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "keyword", "keyword": "  "}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty keyword mute status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"target": bobHandle})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated mute status=%d, want 401", rec.Code)
	}

	// Timeline and search hide the muted author; others remain visible.
	for _, path := range []string{
		"/api/v1/timeline?scope=global&limit=50",
		"/api/v1/search?q=public",
	} {
		rec, out = doJSON(t, h, http.MethodGet, path, nil, aliceToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		rawPosts := mustJSON(out["posts"])
		if containsAny(rawPosts, "bob public post") {
			t.Errorf("%s leaked muted bob post: %s", path, rawPosts)
		}
		if !containsAny(rawPosts, "alice public post") {
			t.Errorf("%s missing alice post: %s", path, rawPosts)
		}
	}
	// Notifications from the muted actor are hidden, AND the list count shrinks.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("alice notifications after mute: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Other accounts are unaffected.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=50", nil, bobToken)
	if !containsAny(mustJSON(out["posts"]), "bob public post") {
		t.Errorf("bob should still see own post: %s", mustJSON(out["posts"]))
	}

	// ---- Mutes: keyword ----
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"keyword": "spoiler"}, aliceToken)
	if rec.Code != http.StatusCreated || out["mute"].(map[string]any)["kind"] != model.MuteKindKeyword {
		t.Fatalf("mute keyword: status=%d body=%s", rec.Code, rec.Body.String())
	}
	keywordID := out["mute"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=50", nil, aliceToken)
	if containsAny(mustJSON(out["posts"]), "SPOILER") {
		t.Errorf("keyword mute failed: %s", mustJSON(out["posts"]))
	}
	// Deleting someone else's mute is 404.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/mutes/"+keywordID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign delete mute status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/mutes/"+keywordID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete keyword mute status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=50", nil, aliceToken)
	if !containsAny(mustJSON(out["posts"]), "SPOILER") {
		t.Errorf("keyword unmute failed: %s", mustJSON(out["posts"]))
	}

	// ---- Bookmarks ----
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+alicePost+"/bookmark", nil, aliceToken)
	if rec.Code != http.StatusCreated || out["bookmarked"] != true {
		t.Fatalf("bookmark: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+alicePost+"/bookmark", nil, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate bookmark: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Viewer-specific bookmarked flag in post views.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+alicePost, nil, aliceToken)
	if rec.Code != http.StatusOK || out["bookmarked"] != true {
		t.Errorf("post view bookmarked = %v", out["bookmarked"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+alicePost, nil, bobToken)
	if rec.Code != http.StatusOK || out["bookmarked"] == true {
		t.Errorf("bob post view bookmarked = %v, want absent/false", out["bookmarked"])
	}
	// Bookmark a muted author's post: it is filtered from the bookmarks list.
	doJSON(t, h, http.MethodPost, "/api/v1/posts/"+bobPost+"/bookmark", nil, aliceToken)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/bookmarks", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || !containsAny(mustJSON(out["posts"]), "alice public post") {
		t.Errorf("bookmarks list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/bookmarks", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated bookmarks status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+alicePost+"/bookmark", nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("unbookmark status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+alicePost, nil, aliceToken)
	if out["bookmarked"] == true {
		t.Errorf("post still marked bookmarked after delete")
	}

	// ---- Blocks ----
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/blocks", map[string]any{"target": carolHandle}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("block carol: status=%d body=%s", rec.Code, rec.Body.String())
	}
	blockID := out["block"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/blocks", map[string]any{"target": carolHandle}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate block: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/blocks", map[string]any{"target": aliceHandle}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("self block status=%d, want 400", rec.Code)
	}
	// Both directions hide content.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=50", nil, aliceToken)
	if containsAny(mustJSON(out["posts"]), "carol public post") {
		t.Errorf("alice timeline leaked blocked carol post: %s", mustJSON(out["posts"]))
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=50", nil, carolToken)
	if containsAny(mustJSON(out["posts"]), "alice public post") {
		t.Errorf("carol timeline leaked blocking alice post: %s", mustJSON(out["posts"]))
	}
	// Blocked interactions are refused in both directions.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + aliceHandle}, carolToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "blocked" {
		t.Errorf("blocked follow: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+alicePost+"/like", nil, carolToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "blocked" {
		t.Errorf("blocked like: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+carolPost+"/reply", map[string]any{"content": "hi"}, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "blocked" {
		t.Errorf("blocked reply: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+carolPost, nil, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "blocked" {
		t.Errorf("blocked post view: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+carolPost, nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Errorf("unrelated user post view status=%d, want 200", rec.Code)
	}

	// Lists contain the records and foreign deletion is rejected.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/mutes", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("alice mutes: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/blocks", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["blocks"].([]any)[0].(map[string]any)["id"] != blockID {
		t.Errorf("alice blocks: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/blocks/"+blockID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign delete block status=%d, want 404", rec.Code)
	}

	// Remove the block: interaction works again.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/blocks/"+blockID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete block status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + aliceHandle}, carolToken)
	if rec.Code != http.StatusCreated {
		t.Errorf("follow after unblock status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Persistence round-trip for mutes/blocks/bookmarks.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	if len(reloaded.ListMutes(aliceID)) != 1 || reloaded.ListMutes(aliceID)[0].ID != bobMuteID {
		t.Errorf("reloaded mutes = %+v", reloaded.ListMutes(aliceID))
	}
	if len(reloaded.ListBlocks(aliceID)) != 0 {
		t.Errorf("reloaded blocks = %+v", reloaded.ListBlocks(aliceID))
	}
	if !reloaded.IsBookmarked(aliceID, bobPost) {
		t.Errorf("bookmark did not persist")
	}
	if reloaded.IsBookmarked(aliceID, alicePost) {
		t.Errorf("deleted bookmark persisted")
	}
	_ = bobID
	_ = carolID
}
