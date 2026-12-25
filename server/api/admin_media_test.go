package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestAdminMediaLibraryAndSelectedCleanup(t *testing.T) {
	h, st, srv := newTestServer(t)
	aliceID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")
	srv.SetMediaDir(t.TempDir())

	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, bytes.Repeat([]byte{0}, 64)...)
	upHero := uploadFile(t, h, adminToken, "hero.png", png)
	if upHero.Code != http.StatusCreated {
		t.Fatalf("upload hero: %d %s", upHero.Code, upHero.Body.String())
	}
	var heroResp map[string]any
	_ = json.Unmarshal(upHero.Body.Bytes(), &heroResp)
	heroID := heroResp["media"].(map[string]any)["id"].(string)

	upUnused := uploadFile(t, h, bobToken, "unused.png", png)
	if upUnused.Code != http.StatusCreated {
		t.Fatalf("upload unused: %d %s", upUnused.Code, upUnused.Body.String())
	}
	var unusedResp map[string]any
	_ = json.Unmarshal(upUnused.Body.Bytes(), &unusedResp)
	unusedID := unusedResp["media"].(map[string]any)["id"].(string)

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) // test server clock
	synthetics := []*model.Media{
		{ID: "vid-1", AccountID: bobID, Filename: "clip.mp4", ContentType: "video/mp4", Size: 2048, CreatedAt: now.Add(-2 * time.Hour)},
		{ID: "aud-1", AccountID: aliceID, Filename: "voice.mp3", ContentType: "audio/mpeg", Size: 512, CreatedAt: now.Add(-3 * time.Hour)},
	}
	for _, m := range synthetics {
		if err := st.AddMedia(m); err != nil {
			t.Fatalf("add synthetic media: %v", err)
		}
	}

	// Reference only heroID through a post.
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "with hero",
		"attachments": []map[string]any{{"url": "/media/" + heroID}},
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}

	// Access control.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/media", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated media list status=%d, want 401", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/media", nil, bobToken); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin media list status=%d, want 403", rec.Code)
	}

	// Full listing with enriched fields.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/media", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin media list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["total"].(float64) != 4 || out["count"].(float64) != 4 || out["orphan_count"].(float64) != 3 || out["referenced_count"].(float64) != 1 {
		t.Errorf("media list counts = %v", out)
	}
	items := out["media"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		byID[item["id"].(string)] = item
	}
	hero := byID[heroID]
	if hero == nil || hero["referenced"] != true || hero["kind"] != "image" || hero["account_username"] != "alice" ||
		hero["url"] != "/media/"+heroID || hero["filename"] != "hero.png" {
		t.Errorf("hero media view = %v", hero)
	}
	unused := byID[unusedID]
	if unused == nil || unused["referenced"] != false || unused["account_username"] != "bob" {
		t.Errorf("unused media view = %v", unused)
	}
	video := byID["vid-1"]
	if video == nil || video["kind"] != "video" || video["account_handle"] != "@bob@social.example" {
		t.Errorf("video media view = %v", video)
	}

	// Filters.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?filter=orphan", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 3 || out["count"].(float64) != 3 {
		t.Errorf("orphan filter = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?filter=referenced", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 1 || out["media"].([]any)[0].(map[string]any)["id"] != heroID {
		t.Errorf("referenced filter = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?kind=video", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 1 || out["media"].([]any)[0].(map[string]any)["id"] != "vid-1" {
		t.Errorf("video kind filter = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?kind=image", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 2 {
		t.Errorf("image kind filter = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?kind=audio", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 1 || out["media"].([]any)[0].(map[string]any)["id"] != "aud-1" {
		t.Errorf("audio kind filter = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?q=unused.png", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 1 || out["media"].([]any)[0].(map[string]any)["id"] != unusedID {
		t.Errorf("filename search = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?q=bob&kind=video", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 1 || out["media"].([]any)[0].(map[string]any)["id"] != "vid-1" {
		t.Errorf("owner search + kind = %v", out)
	}

	// Sorting and paging.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?sort=largest", nil, adminToken)
	if rec.Code != http.StatusOK || out["media"].([]any)[0].(map[string]any)["id"] != "vid-1" {
		t.Errorf("largest sort = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?sort=oldest", nil, adminToken)
	if rec.Code != http.StatusOK || out["media"].([]any)[0].(map[string]any)["id"] != "aud-1" {
		t.Errorf("oldest sort = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media?sort=largest&limit=2&offset=1", nil, adminToken)
	if rec.Code != http.StatusOK || out["total"].(float64) != 4 || out["count"].(float64) != 2 || out["offset"].(float64) != 1 {
		t.Fatalf("paged list = %d %v", rec.Code, out)
	}
	if out["media"].([]any)[0].(map[string]any)["id"] != "aud-1" {
		t.Errorf("paged first item = %v", out["media"].([]any)[0])
	}

	// Invalid query parameters.
	for _, query := range []string{"filter=nope", "kind=nope", "sort=nope"} {
		if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/media?"+query, nil, adminToken); rec.Code != http.StatusBadRequest {
			t.Errorf("invalid %s status=%d, want 400", query, rec.Code)
		}
	}

	// Stats include kind breakdown.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/media/stats", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("media stats: %d %s", rec.Code, rec.Body.String())
	}
	if out["count"].(float64) != 4 || out["orphan_count"].(float64) != 3 {
		t.Errorf("stats counts = %v", out)
	}
	types := out["types"].([]any)
	if len(types) != 4 {
		t.Fatalf("stats types = %v", types)
	}
	wantTypes := []struct {
		kind  string
		count float64
		bytes float64
	}{
		{"image", 2, float64(len(png) * 2)},
		{"video", 1, 2048},
		{"audio", 1, 512},
		{"other", 0, 0},
	}
	for i, want := range wantTypes {
		got := types[i].(map[string]any)
		if got["kind"] != want.kind || got["count"].(float64) != want.count || got["bytes"].(float64) != want.bytes {
			t.Errorf("types[%d] = %v, want %+v", i, got, want)
		}
	}
	if out["total_bytes"].(float64) != float64(len(png)*2+2048+512) {
		t.Errorf("total_bytes = %v", out["total_bytes"])
	}

	// Selected cleanup requires step-up re-auth and confirmation.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/media/cleanup", map[string]any{
		"confirm": true, "ids": []string{"vid-1"},
	}, adminToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "reauth_required" {
		t.Errorf("selected cleanup without reauth: status=%d body=%s", rec.Code, rec.Body.String())
	}
	reauth := adminReauth(t, h, adminToken)
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/media/cleanup", map[string]any{
		"confirm": false, "ids": []string{"vid-1"},
	}, adminToken, reauth)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("selected cleanup without confirm status=%d, want 400", rec.Code)
	}
	rec, out = doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/media/cleanup", map[string]any{
		"confirm": true, "ids": []string{"vid-1", heroID, "missing-media", "vid-1"},
	}, adminToken, reauth)
	if rec.Code != http.StatusOK {
		t.Fatalf("selected cleanup: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["mode"] != "selected" || out["deleted"].(float64) != 1 || out["skipped"].(float64) != 2 || out["bytes_freed"].(float64) != 2048 {
		t.Errorf("selected cleanup result = %v", out)
	}
	if _, err := st.GetMedia("vid-1"); err == nil {
		t.Errorf("selected orphan media still exists")
	}
	if _, err := st.GetMedia(heroID); err != nil {
		t.Errorf("referenced media was deleted by selected cleanup")
	}
	if _, err := st.GetMedia(unusedID); err != nil {
		t.Errorf("unselected orphan was deleted")
	}
	if out["stats"].(map[string]any)["orphan_count"].(float64) != 2 {
		t.Errorf("stats after selected cleanup = %v", out["stats"])
	}

	// Too many selected ids are rejected.
	many := make([]string, 501)
	for i := range many {
		many[i] = fmt.Sprintf("id-%d", i)
	}
	if rec, _ := doAdminReauthJSON(t, h, http.MethodPost, "/api/v1/admin/media/cleanup", map[string]any{
		"confirm": true, "ids": many,
	}, adminToken, reauth); rec.Code != http.StatusBadRequest {
		t.Errorf("too many ids status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Selected cleanup is audited separately from age-based cleanup.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit?action=media.cleanup_selected", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("media.cleanup_selected audit = %s", rec.Body.String())
	}
}
