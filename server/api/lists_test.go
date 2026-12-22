package api_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestListsAndListTimeline(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	carolID, carolToken, carolAcc := registerAccount(t, h, "carol")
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
	createPost(aliceToken, "alice list test post")
	createPost(bobToken, "bob list test post")
	createPost(carolToken, "carol list test post")
	// A remote-authored post from another protocol (seeded directly).
	remoteAuthor := model.Author{Protocol: model.ProtocolNostr, ID: "npub1remote", Handle: "npub1remote", DisplayName: "Remote"}
	remoteID := model.NewID("post")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if err := st.CreatePost(&model.Post{
		ID: remoteID, Author: remoteAuthor, Content: "remote list test post",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolNostr, CanonicalObjectID: remoteID, SourceObjectID: "evt-remote", OriginalTimestamp: now, ReceivedTimestamp: now},
	}); err != nil {
		t.Fatalf("seed remote post: %v", err)
	}

	// Auth required.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/lists", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated lists status=%d, want 401", rec.Code)
	}

	// Create list + validation.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/lists", map[string]any{
		"title": "Tech", "description": "people worth reading",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	list := out["list"].(map[string]any)
	listID := list["id"].(string)
	if list["title"] != "Tech" || list["account_id"] != aliceID || list["member_count"].(float64) != 0 {
		t.Errorf("created list = %v", list)
	}
	for i, body := range []map[string]any{
		{"title": "   "},
		{"title": strings.Repeat("a", 41)},
		{"title": "ok", "description": strings.Repeat("b", 201)},
	} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/lists", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad list #%d status=%d, want 400", i, rec.Code)
		}
	}

	// Update list.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/lists/"+listID, map[string]any{
		"title": "Tech & Friends", "description": "updated",
	}, aliceToken)
	if rec.Code != http.StatusOK || out["list"].(map[string]any)["title"] != "Tech & Friends" {
		t.Errorf("update list: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Add local members: bob by handle target, carol by actor fields.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/lists/"+listID+"/members", map[string]any{"target": bobHandle}, aliceToken)
	if rec.Code != http.StatusCreated || out["created"] != true {
		t.Fatalf("add bob: status=%d body=%s", rec.Code, rec.Body.String())
	}
	bobMemberID := out["member"].(map[string]any)["id"].(string)
	if out["member"].(map[string]any)["author"].(map[string]any)["local_account_id"] != bobID {
		t.Errorf("bob member author = %v", out["member"])
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/lists/"+listID+"/members", map[string]any{"target": bobHandle}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate member: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/lists/"+listID+"/members", map[string]any{
		"protocol": "knotia", "actor_id": carolID, "local_account_id": carolID,
		"handle": carolAcc["handle"], "display_name": carolAcc["display_name"],
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add carol: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Add the remote author.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/lists/"+listID+"/members", map[string]any{
		"protocol": "nostr", "actor_id": "npub1remote", "handle": "npub1remote", "display_name": "Remote",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add remote: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// List detail shows members; contains query finds membership.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/lists/"+listID, nil, aliceToken)
	if rec.Code != http.StatusOK || len(out["list"].(map[string]any)["members"].([]any)) != 3 {
		t.Fatalf("list detail: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/lists?actor_protocol=knotia&actor_id="+url.QueryEscape(bobID), nil, aliceToken)
	if rec.Code != http.StatusOK || out["lists"].([]any)[0].(map[string]any)["contains_member_id"] != bobMemberID {
		t.Errorf("contains query: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// List timeline contains only member-authored posts (including remote).
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/lists/"+listID+"/timeline", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list timeline: status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := mustJSON(out["posts"])
	if !containsAny(body, "bob list test post", "carol list test post", "remote list test post") || containsAny(body, "alice list test post") {
		t.Errorf("list timeline posts = %s", body)
	}
	if out["count"].(float64) != 3 {
		t.Errorf("list timeline count = %v, want 3", out["count"])
	}

	// Private to owner: Bob cannot read/modify Alice's list.
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/lists/" + listID, nil},
		{http.MethodPatch, "/api/v1/lists/" + listID, map[string]any{"title": "hijack"}},
		{http.MethodDelete, "/api/v1/lists/" + listID, nil},
		{http.MethodGet, "/api/v1/lists/" + listID + "/timeline", nil},
		{http.MethodPost, "/api/v1/lists/" + listID + "/members", map[string]any{"target": bobHandle}},
		{http.MethodDelete, "/api/v1/lists/" + listID + "/members/" + bobMemberID, nil},
	} {
		rec, _ = doJSON(t, h, tc.method, tc.path, tc.body, bobToken)
		if rec.Code != http.StatusNotFound {
			t.Errorf("foreign %s %s status=%d, want 404", tc.method, tc.path, rec.Code)
		}
	}

	// Mutes still hide members from the viewer's list timeline.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/mutes", map[string]any{"target": bobHandle}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mute bob status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/lists/"+listID+"/timeline", nil, aliceToken)
	if rec.Code != http.StatusOK || containsAny(mustJSON(out["posts"]), "bob list test post") || !containsAny(mustJSON(out["posts"]), "carol list test post") {
		t.Errorf("list timeline after mute: %s", rec.Body.String())
	}

	// Remove a member.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/lists/"+listID+"/members/"+bobMemberID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("remove member status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/lists/"+listID+"/members/"+bobMemberID, nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("second remove member status=%d, want 404", rec.Code)
	}

	// Persistence of lists, members and saved searches.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{"query": "golang"}, aliceToken)
	if rec.Code != http.StatusCreated || out["created"] != true {
		t.Fatalf("save search: status=%d body=%s", rec.Code, rec.Body.String())
	}
	searchID := out["search"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{"query": "GOLANG"}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false {
		t.Errorf("duplicate saved search: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{"query": "  "}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty saved search status=%d, want 400", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/saved-searches/"+searchID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign delete saved search status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/saved-searches/"+searchID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete saved search status=%d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{"query": "persist me"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create persist search status=%d", rec.Code)
	}

	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	lists := reloaded.ListLists(aliceID)
	if len(lists) != 1 || lists[0].Title != "Tech & Friends" {
		t.Errorf("reloaded lists = %+v", lists)
	}
	members := reloaded.ListListMembers(listID)
	if len(members) != 2 {
		t.Errorf("reloaded members = %+v", members)
	}
	if searches := reloaded.ListSavedSearches(aliceID); len(searches) != 1 || searches[0].Query != "persist me" {
		t.Errorf("reloaded saved searches = %+v", searches)
	}

	// Delete list.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/lists/"+listID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete list status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/lists/"+listID, nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("get deleted list status=%d, want 404", rec.Code)
	}
	_ = carolID
	_ = carolToken
}
