package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/model"
)

func TestCustomEmojiCatalogAPI(t *testing.T) {
	h, st, _ := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "admin")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Public list starts empty.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/emojis", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Fatalf("initial public emojis: %d %s", rec.Code, rec.Body.String())
	}

	// Non-admin cannot manage catalog.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/emojis", nil, bobToken); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "x", "url": "https://example.test/x.png",
	}, bobToken); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin create status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/emojis", nil, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("admin list status=%d", rec.Code)
	}

	// Validation errors.
	badCases := []map[string]any{
		{"shortcode": "", "url": "https://example.test/x.png"},
		{"shortcode": "bad code!", "url": "https://example.test/x.png"},
		{"shortcode": strings.Repeat("a", 33), "url": "https://example.test/x.png"},
		{"shortcode": "ok", "url": ""},
		{"shortcode": "ok", "url": "ftp://example.test/x.png"},
		{"shortcode": "ok", "url": "javascript:alert(1)"},
		{"shortcode": "ok", "url": "/media/missing"},
		{"shortcode": "ok", "url": "https://example.test/x.png", "category": strings.Repeat("c", 41)},
	}
	for i, body := range badCases {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", body, adminToken)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad create %d: status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}

	// Add media to test /media/ URL validation.
	if err := st.AddMedia(&model.Media{ID: "m1", AccountID: "owner", ContentType: "image/png", Size: 100}); err != nil {
		t.Fatalf("add media: %v", err)
	}

	// Create via http URL; shortcode is normalized (trim colons, lowercase).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": ":BlobCat:", "url": "https://cdn.example/blobcat.png", "category": "cats",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create emoji: %d %s", rec.Code, rec.Body.String())
	}
	emoji, _ := out["emoji"].(map[string]any)
	if emoji["shortcode"] != "blobcat" || emoji["url"] != "https://cdn.example/blobcat.png" ||
		emoji["category"] != "cats" || emoji["enabled"] != true {
		t.Fatalf("created emoji = %v", emoji)
	}
	// Duplicate conflict.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "blobcat", "url": "https://cdn.example/other.png",
	}, adminToken)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Media URL and disabled state.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "media-emoji", "url": "/media/m1", "enabled": false,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create media emoji: %d %s", rec.Code, rec.Body.String())
	}
	// Another enabled emoji with no category (sorted after categorized).
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/emojis", map[string]any{
		"shortcode": "zebra", "url": "https://cdn.example/zebra.gif",
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create zebra: %d %s", rec.Code, rec.Body.String())
	}

	// Public list: enabled only, categorized first, shortcode order inside category.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/emojis", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("public list: %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("public cache-control = %q", cc)
	}
	emojis, _ := out["emojis"].([]any)
	first, _ := emojis[0].(map[string]any)
	second, _ := emojis[1].(map[string]any)
	if first["shortcode"] != "blobcat" || first["category"] != "cats" || second["shortcode"] != "zebra" {
		t.Fatalf("public order = %v", emojis)
	}
	if _, hasEnabled := first["enabled"]; hasEnabled {
		t.Fatalf("public emoji view must not expose enabled/timestamps: %v", first)
	}

	// Admin list includes disabled entry, counts and categories.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/emojis", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 || out["enabled"].(float64) != 2 {
		t.Fatalf("admin list: %d %s", rec.Code, rec.Body.String())
	}
	if limit, _ := out["limit"].(float64); limit <= 0 {
		t.Fatalf("missing limit in admin list: %v", out)
	}
	cats, _ := out["categories"].([]any)
	if len(cats) != 1 || cats[0] != "cats" {
		t.Fatalf("categories = %v", out["categories"])
	}

	// Update URL/category/enabled.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/emojis/blobcat", map[string]any{
		"url": "https://cdn.example/blobcat-v2.png", "category": "pets", "enabled": false,
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch emoji: %d %s", rec.Code, rec.Body.String())
	}
	updated, _ := out["emoji"].(map[string]any)
	if updated["url"] != "https://cdn.example/blobcat-v2.png" || updated["category"] != "pets" || updated["enabled"] != false {
		t.Fatalf("updated emoji = %v", updated)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/emojis", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("public after disable: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/emojis/missing", map[string]any{"enabled": true}, adminToken); rec.Code != http.StatusNotFound {
		t.Fatalf("patch missing status=%d", rec.Code)
	}

	// Delete.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/emojis/blobcat", nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete emoji: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/admin/emojis/blobcat", nil, adminToken); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/emojis", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("admin list after delete: %d %s", rec.Code, rec.Body.String())
	}
}
