package api_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestThreadMute(t *testing.T) {
	h, st, _ := newTestServer(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	_, carolToken, _ := registerAccount(t, h, "carol")

	postID := func(out map[string]any) string {
		t.Helper()
		p, ok := out["post"].(map[string]any)
		if !ok {
			t.Fatalf("response missing post: %v", out)
		}
		id, _ := p["id"].(string)
		if id == "" {
			t.Fatalf("response missing post id: %v", out)
		}
		return id
	}
	create := func(token, content string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": content}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
		}
		return postID(out)
	}
	reply := func(token, parent, content string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+parent+"/reply", map[string]any{"content": content}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
		}
		return postID(out)
	}

	root := create(aliceToken, "alice discussion root")
	reply1 := reply(bobToken, root, "bob reply one")
	reply2 := reply(carolToken, reply1, "carol reply two")
	unrelated := create(bobToken, "unrelated bob post")

	// Reply notifications exist for alice before muting.
	notificationCount := func() int {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("notifications: %d %s", rec.Code, rec.Body.String())
		}
		items, _ := out["notifications"].([]any)
		return len(items)
	}
	if n := notificationCount(); n != 1 {
		t.Fatalf("initial notifications = %d, want 1", n)
	}

	// Thread root resolution is exposed on post views.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/posts/"+reply2, nil, aliceToken)
	if rec.Code != http.StatusOK || out["thread_root_id"] != root || out["viewer_thread_muted"] == true {
		t.Fatalf("pre-mute reply2 view: %d %s", rec.Code, rec.Body.String())
	}

	timelineIDs := func() map[string]bool {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&limit=100", nil, aliceToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("timeline: %d %s", rec.Code, rec.Body.String())
		}
		ids := map[string]bool{}
		for _, raw := range out["posts"].([]any) {
			ids[raw.(map[string]any)["id"].(string)] = true
		}
		return ids
	}
	before := timelineIDs()
	if !before[root] || !before[reply1] || !before[reply2] || !before[unrelated] {
		t.Fatalf("pre-mute timeline ids = %v", before)
	}

	// Muting a deep reply resolves and mutes the conversation root.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "thread", "post_id": reply2}, aliceToken)
	if rec.Code != http.StatusCreated || out["created"] != true {
		t.Fatalf("create thread mute: %d %s", rec.Code, rec.Body.String())
	}
	mute := out["mute"].(map[string]any)
	muteID, _ := mute["id"].(string)
	if mute["kind"] != "thread" || mute["post_id"] != root || muteID == "" {
		t.Fatalf("thread mute = %v", mute)
	}
	// Idempotent for the same conversation, even when addressed from the root.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "thread", "post_id": root}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false || out["mute"].(map[string]any)["id"] != muteID {
		t.Fatalf("duplicate thread mute: %d %s", rec.Code, rec.Body.String())
	}

	// Listing groups thread mutes separately with a preview.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/mutes", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list mutes: %d %s", rec.Code, rec.Body.String())
	}
	threads, _ := out["threads"].([]any)
	if len(threads) != 1 || out["count"].(float64) != 1 || len(out["accounts"].([]any)) != 0 {
		t.Fatalf("mutes listing = %s", rec.Body.String())
	}
	listed := threads[0].(map[string]any)
	if listed["post_id"] != root || listed["post_preview"] != "alice discussion root" {
		t.Fatalf("listed thread mute = %v", listed)
	}

	// The whole conversation disappears from timeline, notifications and listings.
	after := timelineIDs()
	if after[root] || after[reply1] || after[reply2] {
		t.Fatalf("muted thread still in timeline: %v", after)
	}
	if !after[unrelated] {
		t.Fatalf("unrelated post missing from timeline: %v", after)
	}
	if n := notificationCount(); n != 0 {
		t.Fatalf("notifications after mute = %d, want 0", n)
	}
	// New replies in the muted conversation still store but stay hidden.
	reply3 := reply(bobToken, root, "bob reply three")
	if n := notificationCount(); n != 0 {
		t.Fatalf("notifications after new reply in muted thread = %d, want 0", n)
	}
	if stored := st.ListNotifications(aliceID); len(stored) != 2 {
		t.Fatalf("stored notifications = %d, want 2", len(stored))
	}
	// Direct post view reports the muted state for toggle controls.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+reply3, nil, aliceToken)
	if rec.Code != http.StatusOK || out["viewer_thread_muted"] != true || out["viewer_thread_mute_id"] != muteID {
		t.Fatalf("muted post view: %d %s", rec.Code, rec.Body.String())
	}

	// Validation and ownership.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "thread"}, aliceToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("missing post_id: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "thread", "post_id": "post-missing"}, aliceToken); rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Fatalf("missing post: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "bogus"}, aliceToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("bogus kind: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/mutes/"+muteID, nil, bobToken); rec.Code != http.StatusNotFound {
		t.Fatalf("bob deleting alice mute status=%d", rec.Code)
	}

	// Unmuting restores the timeline and notifications.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/mutes/"+muteID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete mute: %d %s", rec.Code, rec.Body.String())
	}
	restored := timelineIDs()
	if !restored[root] || !restored[reply1] || !restored[reply2] || !restored[reply3] {
		t.Fatalf("timeline after unmute = %v", restored)
	}
	if n := notificationCount(); n != 2 {
		t.Fatalf("notifications after unmute = %d, want 2", n)
	}

	// Thread mutes survive a snapshot round-trip.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"kind": "thread", "post_id": root}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("re-mute: %d %s", rec.Code, rec.Body.String())
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	found := false
	for _, m := range loaded.ListMutes(aliceID) {
		if m.Kind == "thread" && m.PostID == root {
			found = true
		}
	}
	if !found {
		t.Fatalf("thread mute lost after reload")
	}
}
