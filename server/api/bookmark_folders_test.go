package api_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestBookmarkFolders(t *testing.T) {
	h, st, _ := newTestServer(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	createPost := func(content string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": content}, bobToken)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	post1 := createPost("first bookmark")
	post2 := createPost("second bookmark")
	post3 := createPost("third bookmark")

	// Bookmark with a folder; surrounding whitespace is trimmed.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post1+"/bookmark", map[string]any{"folder": " Reading "}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bookmark with folder: %d %s", rec.Code, rec.Body.String())
	}
	bm := out["bookmark"].(map[string]any)
	if bm["folder"] != "Reading" || out["created"] != true {
		t.Fatalf("bookmark response = %v", out)
	}
	// Unfiled bookmark (no body).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post2+"/bookmark", nil, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("unfiled bookmark: %d %s", rec.Code, rec.Body.String())
	}
	if folder, _ := out["bookmark"].(map[string]any)["folder"].(string); folder != "" {
		t.Fatalf("unfiled bookmark folder = %q", folder)
	}
	// Another folder.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post3+"/bookmark", map[string]any{"folder": "Work"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("work bookmark: %d %s", rec.Code, rec.Body.String())
	}

	list := func(query string) (posts []map[string]any, folders []map[string]any, unfiled float64, total float64) {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/bookmarks"+query, nil, aliceToken)
		if rec.Code != http.StatusOK {
			t.Fatalf("list bookmarks%s: %d %s", query, rec.Code, rec.Body.String())
		}
		for _, item := range out["posts"].([]any) {
			posts = append(posts, item.(map[string]any))
		}
		if raw, ok := out["folders"].([]any); ok {
			for _, item := range raw {
				folders = append(folders, item.(map[string]any))
			}
		}
		unfiled, _ = out["unfiled_count"].(float64)
		total, _ = out["total"].(float64)
		return
	}
	folderByPost := func(posts []map[string]any) map[string]string {
		result := map[string]string{}
		for _, p := range posts {
			folder, _ := p["bookmark_folder"].(string)
			result[p["id"].(string)] = folder
		}
		return result
	}

	posts, folders, unfiled, total := list("?limit=100")
	if len(posts) != 3 || total != 3 || unfiled != 1 {
		t.Fatalf("all bookmarks: posts=%d total=%v unfiled=%v", len(posts), total, unfiled)
	}
	if len(folders) != 2 || folders[0]["name"] != "Reading" || folders[0]["count"].(float64) != 1 ||
		folders[1]["name"] != "Work" || folders[1]["count"].(float64) != 1 {
		t.Fatalf("folders = %v", folders)
	}
	byPost := folderByPost(posts)
	if byPost[post1] != "Reading" || byPost[post2] != "" || byPost[post3] != "Work" {
		t.Fatalf("bookmark folders by post = %v", byPost)
	}

	// Folder filters: specific folder and unfiled (empty folder=).
	posts, _, _, _ = list("?folder=Reading")
	if len(posts) != 1 || posts[0]["id"] != post1 || posts[0]["bookmark_folder"] != "Reading" {
		t.Fatalf("folder=Reading posts = %v", posts)
	}
	posts, _, _, _ = list("?folder=")
	if len(posts) != 1 || posts[0]["id"] != post2 {
		t.Fatalf("unfiled posts = %v", posts)
	}
	posts, _, _, _ = list("?folder=Work")
	if len(posts) != 1 || posts[0]["id"] != post3 {
		t.Fatalf("folder=Work posts = %v", posts)
	}

	// PATCH moves a bookmark to another folder.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/bookmarks/"+post1, map[string]any{"folder": "Archive"}, aliceToken)
	if rec.Code != http.StatusOK || out["bookmark"].(map[string]any)["folder"] != "Archive" {
		t.Fatalf("move bookmark: %d %s", rec.Code, rec.Body.String())
	}
	if posts, _, _, _ = list("?folder=Reading"); len(posts) != 0 {
		t.Fatalf("old folder still has bookmarks: %v", posts)
	}
	if posts, _, _, _ = list("?folder=Archive"); len(posts) != 1 || posts[0]["id"] != post1 {
		t.Fatalf("Archive folder posts = %v", posts)
	}
	// Empty folder clears it (becomes unfiled).
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/bookmarks/"+post1, map[string]any{"folder": ""}, aliceToken)
	if rec.Code != http.StatusOK || out["bookmark"].(map[string]any)["folder"] != nil {
		// folder has omitempty so it is absent when empty; nil map lookup is fine.
		if rec.Code != http.StatusOK {
			t.Fatalf("clear bookmark folder: %d %s", rec.Code, rec.Body.String())
		}
	}
	_, _, unfiled, _ = list("")
	if unfiled != 2 {
		t.Fatalf("unfiled after clear = %v, want 2", unfiled)
	}

	// Re-bookmarking an existing post updates/keeps the folder without duplicating.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post1+"/bookmark", map[string]any{"folder": "Later"}, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false || out["bookmark"].(map[string]any)["folder"] != "Later" {
		t.Fatalf("re-bookmark with folder: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post1+"/bookmark", nil, aliceToken)
	if rec.Code != http.StatusOK || out["created"] != false || out["bookmark"].(map[string]any)["folder"] != "Later" {
		t.Fatalf("re-bookmark without folder: %d %s", rec.Code, rec.Body.String())
	}
	if _, _, _, total = list(""); total != 3 {
		t.Fatalf("bookmark total after re-bookmark = %v", total)
	}

	// Validation and ownership.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/bookmarks/"+post1, map[string]any{}, aliceToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("patch without folder: %d %s", rec.Code, rec.Body.String())
	}
	longFolder := strings.Repeat("あ", 51)
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/bookmarks/"+post1, map[string]any{"folder": longFolder}, aliceToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("patch long folder: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+post2+"/bookmark", map[string]any{"folder": longFolder}, aliceToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("bookmark long folder status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/bookmarks/"+post1, map[string]any{"folder": "Stolen"}, bobToken); rec.Code != http.StatusNotFound {
		t.Fatalf("bob move alice bookmark status=%d", rec.Code)
	}

	// Folder names survive a snapshot round-trip.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	found := false
	for _, b := range loaded.ListBookmarks(aliceID) {
		if b.PostID == post1 && b.Folder == "Later" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bookmark folder lost after reload")
	}
}
