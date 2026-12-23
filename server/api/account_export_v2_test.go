package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// Minimal valid 1x1 PNG.
var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
	0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0,
	0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0x00, 0x00,
	0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

func TestAccountArchiveV2MediaAndDMs(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	dir := t.TempDir()
	srv.SetMediaDir(dir)
	srv.SetInstanceURL("https://knotia.test")
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	carolID, carolToken, _ := registerAccount(t, h, "carol")
	bobHandle := bobAcc["handle"].(string)

	// Alice owns a media file stored through the same local backend.
	storage := mediapkg.NewLocal(dir)
	media := &model.Media{
		ID: "alice-media", AccountID: aliceID, Filename: "pixel.png",
		ContentType: "image/png", Size: int64(len(testPNG)), Width: 1, Height: 1,
		Storage: "local", CreatedAt: now,
	}
	key := "alice-media.png"
	if err := storage.Put(context.Background(), key, testPNG, "image/png"); err != nil {
		t.Fatalf("store media: %v", err)
	}
	if err := st.AddMedia(media); err != nil {
		t.Fatalf("AddMedia: %v", err)
	}

	// Alice posts with the media attachment.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "post with archived image", "visibility": "public",
		"attachments": []map[string]any{{"url": "/media/alice-media", "media_type": "image/png", "description": "pixel"}},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Alice and Bob have a direct DM with an attachment.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations", map[string]any{
		"participants": []string{bobHandle},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create dm: status=%d body=%s", rec.Code, rec.Body.String())
	}
	convID := out["conversation"].(map[string]any)["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{
		"content":     "hello bob with image",
		"attachments": []map[string]any{{"url": "/media/alice-media", "media_type": "image/png"}},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("alice dm message: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{
		"content": "reply from bob",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob dm message: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Export Alice.
	rec = doRaw(t, h, http.MethodGet, "/api/v1/accounts/me/export", "", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var archive map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &archive); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if archive["version"].(float64) != 2 {
		t.Fatalf("archive version = %v, want 2", archive["version"])
	}
	mediaList := archive["media"].([]any)
	if len(mediaList) != 1 {
		t.Fatalf("exported media = %d, want 1", len(mediaList))
	}
	exportedMedia := mediaList[0].(map[string]any)
	if exportedMedia["id"] != "alice-media" || exportedMedia["data_base64"] == "" || exportedMedia["content_type"] != "image/png" {
		t.Errorf("exported media = %v", exportedMedia)
	}
	dmList := archive["dm_conversations"].([]any)
	if len(dmList) != 1 {
		t.Fatalf("exported dm conversations = %d, want 1", len(dmList))
	}
	exportedDM := dmList[0].(map[string]any)
	if len(exportedDM["messages"].([]any)) != 2 {
		t.Errorf("exported dm messages = %d, want 2", len(exportedDM["messages"].([]any)))
	}
	archiveBytes := rec.Body.Bytes()

	// Import into Carol.
	rec = doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", archiveBytes, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var imported struct {
		Imported map[string]any `json:"imported"`
		Errors   []string       `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	imp := imported.Imported
	if imp["media"].(float64) != 1 || imp["dm_conversations"].(float64) != 1 || imp["dm_messages"].(float64) != 2 {
		t.Errorf("imported summary = %v (errors=%v)", imp, imported.Errors)
	}

	// Carol has the imported media and post attachment points to the new media ID.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/media", nil, carolToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("carol media: status=%d body=%s", rec.Code, rec.Body.String())
	}
	carolMediaID := out["media"].([]any)[0].(map[string]any)["id"].(string)
	if carolMediaID == "alice-media" {
		t.Errorf("imported media should receive a new ID")
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+carolID+"/posts", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("carol posts: status=%d body=%s", rec.Code, rec.Body.String())
	}
	carolPost := out["posts"].([]any)[0].(map[string]any)
	att := carolPost["attachments"].([]any)[0].(map[string]any)
	if att["url"] != "/media/"+carolMediaID {
		t.Errorf("imported post attachment = %v, want /media/%s", att["url"], carolMediaID)
	}

	// Carol has the direct conversation with Bob including the remapped attachment.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, carolToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("carol conversations: status=%d body=%s", rec.Code, rec.Body.String())
	}
	carolConvID := out["conversations"].([]any)[0].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+carolConvID+"/messages", nil, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("carol messages: status=%d body=%s", rec.Code, rec.Body.String())
	}
	msgs := out["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("carol dm messages = %d, want 2", len(msgs))
	}
	first := msgs[0].(map[string]any)
	if first["sender_id"] != carolID || first["content"] != "hello bob with image" {
		t.Errorf("imported first message = %v", first)
	}
	if dmAtt := first["attachments"].([]any); len(dmAtt) != 1 || dmAtt[0].(map[string]any)["url"] != "/media/"+carolMediaID {
		t.Errorf("imported dm attachment = %v", first["attachments"])
	}
	if second := msgs[1].(map[string]any); second["content"] != "reply from bob" || second["sender_id"] != bobID {
		t.Errorf("imported second message = %v (bobID=%s)", second, bobID)
	}

	// Re-importing the same archive is idempotent for media and DMs.
	rec = doRaw(t, h, http.MethodPost, "/api/v1/accounts/me/import", "application/json", archiveBytes, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("second import: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode second import: %v", err)
	}
	imp = imported.Imported
	if imp["media"].(float64) != 0 || imp["media_skipped"].(float64) != 1 ||
		imp["dm_conversations"].(float64) != 0 || imp["dm_conversations_skipped"].(float64) != 1 ||
		imp["dm_messages"].(float64) != 0 || imp["dm_messages_skipped"].(float64) != 2 {
		t.Errorf("second import summary = %v", imp)
	}
	// Media bytes are still retrievable by Carol.
	req := httptest.NewRequest(http.MethodGet, "/media/"+carolMediaID, nil)
	mediaRec := httptest.NewRecorder()
	h.ServeHTTP(mediaRec, req)
	if mediaRec.Code != http.StatusOK || mediaRec.Body.Len() == 0 {
		t.Errorf("imported media fetch status=%d len=%d", mediaRec.Code, mediaRec.Body.Len())
	}
}
