package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

func newTestHandlerWithMedia(t *testing.T) (http.Handler, *store.Memory, string) {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	mediaDir := t.TempDir()
	srv.SetMediaDir(mediaDir)
	return srv.Handler(), st, mediaDir
}

func uploadFile(t *testing.T, h http.Handler, token, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestProfileMediaAndPostEditing(t *testing.T) {
	h, _, _ := newTestHandlerWithMedia(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// ---- Profile editing ----
	rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{
		"display_name": "Alice A",
		"bio":          "Hello from KNOTIA",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update profile: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["display_name"] != "Alice A" || out["bio"] != "Hello from KNOTIA" {
		t.Fatalf("updated profile = %v", out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID, nil)
	if rec.Code != http.StatusOK || out["display_name"] != "Alice A" || out["bio"] != "Hello from KNOTIA" {
		t.Fatalf("get account after profile update: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"javascript:alert(1)", "/media/does-not-exist", "ftp://example.com/a.png"} {
		rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"avatar_url": bad}, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("avatar_url %q status=%d, want 400", bad, rec.Code)
		}
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"bio": "x"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated profile update status=%d, want 401", rec.Code)
	}

	// ---- Media upload ----
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, bytes.Repeat([]byte{0}, 64)...)
	if rec := uploadFile(t, h, "", "a.png", png); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated upload status=%d, want 401", rec.Code)
	}
	rec = uploadFile(t, h, aliceToken, "a.png", png)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload png: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var uploaded struct {
		Media map[string]any `json:"media"`
		URL   string         `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if uploaded.URL == "" || uploaded.Media["content_type"] != "image/png" || uploaded.Media["account_id"] != aliceID {
		t.Fatalf("upload response = %s", rec.Body.String())
	}
	mediaURL := uploaded.URL
	if uploaded.Media["storage"] != "local" {
		t.Errorf("uploaded storage backend = %v, want local", uploaded.Media["storage"])
	}

	// Owner media library lists only the caller's uploads.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/media", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("alice media list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	items := out["media"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["url"] != mediaURL || out["storage"] != "local" {
		t.Errorf("alice media list = %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/media", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("bob media list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/media", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated media list status=%d, want 401", rec.Code)
	}

	// Public serve with correct headers.
	req := httptest.NewRequest(http.MethodGet, mediaURL, nil)
	serveRec := httptest.NewRecorder()
	h.ServeHTTP(serveRec, req)
	if serveRec.Code != http.StatusOK || serveRec.Header().Get("Content-Type") != "image/png" || serveRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("serve media: status=%d headers=%v", serveRec.Code, serveRec.Header())
	}
	if !bytes.Equal(serveRec.Body.Bytes(), png) {
		t.Errorf("served media body differs from upload")
	}
	if serveRec := uploadFile(t, h, aliceToken, "note.txt", []byte("not an image")); serveRec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("upload text status=%d, want 415", serveRec.Code)
	}

	// Use uploaded media as avatar.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"avatar_url": mediaURL}, aliceToken)
	if rec.Code != http.StatusOK || out["avatar_url"] != mediaURL {
		t.Fatalf("set avatar: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// ---- Post with attachment ----
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "with image",
		"attachments": []map[string]any{{"url": mediaURL, "description": "a test image"}},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post with attachment: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	postID := post["id"].(string)
	atts, _ := post["attachments"].([]any)
	if len(atts) != 1 {
		t.Fatalf("post attachments = %v", post["attachments"])
	}
	att := atts[0].(map[string]any)
	if att["url"] != mediaURL || att["media_type"] != "image/png" || att["description"] != "a test image" {
		t.Errorf("attachment = %v", att)
	}
	// Another account cannot attach Alice's media.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "steal",
		"attachments": []map[string]any{{"url": mediaURL}},
	}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign attachment status=%d, want 403", rec.Code)
	}
	// Unknown media is rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content":     "bad",
		"attachments": []map[string]any{{"url": "/media/nope"}},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown media attachment status=%d, want 400", rec.Code)
	}
	// Too many attachments.
	many := make([]map[string]any, 5)
	for i := range many {
		many[i] = map[string]any{"url": mediaURL}
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "many", "attachments": many,
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("too many attachments status=%d, want 400", rec.Code)
	}

	// ---- Post editing ----
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{"content": "hacked"}, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-owner edit status=%d, want 403", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content":         "edited content",
		"content_warning": "cw",
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	edited := out["post"].(map[string]any)
	if edited["content"] != "edited content" || edited["content_warning"] != "cw" || edited["edited"] != true || edited["updated_at"] == nil {
		t.Fatalf("edited post = %v", edited)
	}
	if editedAtts, _ := edited["attachments"].([]any); len(editedAtts) != 1 {
		t.Errorf("edit without attachments field should keep attachments: %v", edited["attachments"])
	}
	// Clearing content without attachments is rejected.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+postID, map[string]any{
		"content":     " ",
		"attachments": []map[string]any{},
	}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty edit status=%d, want 400", rec.Code)
	}
	// Editing the author's display name later still propagates to author snapshot.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{"display_name": "Alice Renamed"}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get edited post: status=%d", rec.Code)
	}
	if author := out["author"].(map[string]any); author["display_name"] != "Alice Renamed" {
		t.Errorf("post author not refreshed after profile update: %v", author)
	}

	// ---- Media deletion ----
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/media/"+uploaded.Media["id"].(string), nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign media delete status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/media/"+uploaded.Media["id"].(string), nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("media delete status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, mediaURL, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("deleted media status=%d, want 404", rec.Code)
	}
}
