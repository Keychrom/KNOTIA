package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

func newDraftTestServer(t *testing.T, initial time.Time) (http.Handler, *api.Server, *store.Memory, func(time.Duration)) {
	t.Helper()
	now := initial
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(activitypub.New(), nostr.New(), atproto.New())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	return srv.Handler(), srv, st, func(d time.Duration) { now = now.Add(d) }
}

func TestDraftsAndScheduledPosts(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	h, srv, st, advance := newDraftTestServer(t, now)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Auth required.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/drafts", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated drafts status=%d, want 401", rec.Code)
	}

	// Create a manual draft with a poll.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "draft body", "visibility": "public",
		"poll": map[string]any{"options": []string{"Yes", "No"}, "multiple": false, "expires_in": 3600},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create draft: status=%d body=%s", rec.Code, rec.Body.String())
	}
	draft := out["draft"].(map[string]any)
	draftID := draft["id"].(string)
	if draft["status"] != "draft" || draft["scheduled_at"] != nil || draft["account_id"] != aliceID {
		t.Errorf("draft = %v", draft)
	}
	if len(draft["poll"].(map[string]any)["options"].([]any)) != 2 {
		t.Errorf("draft poll = %v", draft["poll"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/drafts", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("list drafts: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Update draft content, keeping the poll.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/drafts/"+draftID, map[string]any{
		"content": "updated draft body", "visibility": "public",
		"poll": map[string]any{"options": []string{"Yes", "No"}, "multiple": false, "expires_in": 3600},
	}, aliceToken)
	if rec.Code != http.StatusOK || out["draft"].(map[string]any)["content"] != "updated draft body" || out["draft"].(map[string]any)["poll"] == nil {
		t.Errorf("update draft: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// PUT replaces the whole draft; omitting the poll removes it.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/drafts/"+draftID, map[string]any{
		"content": "updated draft body", "visibility": "public",
		"poll": map[string]any{"options": []string{"Yes", "No"}, "multiple": false, "expires_in": 3600},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("re-update draft: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Ownership checks.
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/drafts/" + draftID, nil},
		{http.MethodPut, "/api/v1/drafts/" + draftID, map[string]any{"content": "hijack"}},
		{http.MethodDelete, "/api/v1/drafts/" + draftID, nil},
		{http.MethodPost, "/api/v1/drafts/" + draftID + "/publish", nil},
	} {
		rec, _ = doJSON(t, h, tc.method, tc.path, tc.body, bobToken)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s by bob status=%d, want 404", tc.method, tc.path, rec.Code)
		}
	}

	// Validation.
	bad := []map[string]any{
		{"content": "   "},
		{"content": "x", "visibility": "bogus"},
		{"content": "x", "scheduled_at": "not-a-date"},
		{"content": "x", "scheduled_at": now.Add(-time.Hour).Format(time.RFC3339)},
		{"content": "x", "attachments": []map[string]any{{"url": "ftp://example.com/x"}}},
		{"content": "x", "poll": map[string]any{"options": []string{"only"}}},
		{"content": "x", "quoted_post_id": "urn:knotia:post:missing"},
	}
	for i, body := range bad {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/drafts", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad draft #%d status=%d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}

	// Publish now (with poll).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts/"+draftID+"/publish", nil, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish draft: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	if post["content"] != "updated draft body" || post["poll"] == nil {
		t.Errorf("published post = %v", post)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/drafts", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("drafts after publish = %s", rec.Body.String())
	}

	// Schedule a post in the future.
	scheduleAt := now.Add(time.Hour).Format(time.RFC3339)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "scheduled post", "visibility": "public", "scheduled_at": scheduleAt,
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("schedule draft: status=%d body=%s", rec.Code, rec.Body.String())
	}
	scheduled := out["draft"].(map[string]any)
	if scheduled["status"] != "scheduled" || scheduled["scheduled_at"] == nil {
		t.Errorf("scheduled draft = %v", scheduled)
	}
	// Not due yet.
	srv.ProcessDueScheduled(context.Background())
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/drafts?status=scheduled", nil, aliceToken)
	if out["count"].(float64) != 1 {
		t.Errorf("scheduled draft published too early: %s", rec.Body.String())
	}

	// Advance the clock and process due posts.
	cur := now
	advance(2 * time.Hour)
	cur = cur.Add(2 * time.Hour)
	srv.ProcessDueScheduled(context.Background())
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/drafts", nil, aliceToken)
	if out["count"].(float64) != 0 {
		t.Errorf("scheduled draft not removed after publish: %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=home&limit=20", nil, aliceToken)
	if !containsAny(mustJSON(out["posts"]), "scheduled post") {
		t.Errorf("scheduled post not published to timeline: %s", rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if !containsAny(mustJSON(out["notifications"]), "scheduled_post", post["id"].(string)) {
		t.Errorf("scheduled publish notification missing: %s", rec.Body.String())
	}

	// A scheduled post that fails at publish time is kept with status failed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "quoted target", "visibility": "public"}, aliceToken)
	quotedID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "quote scheduled", "quoted_post_id": quotedID,
		"scheduled_at": cur.Add(time.Hour).Format(time.RFC3339),
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("schedule quote: status=%d body=%s", rec.Code, rec.Body.String())
	}
	failedDraftID := out["draft"].(map[string]any)["id"].(string)
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+quotedID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete quoted post status=%d", rec.Code)
	}
	advance(2 * time.Hour)
	cur = cur.Add(2 * time.Hour)
	srv.ProcessDueScheduled(context.Background())
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/drafts?status=failed", nil, aliceToken)
	failedList := out["drafts"].([]any)
	if rec.Code != http.StatusOK || len(failedList) != 1 {
		t.Fatalf("failed drafts = %s", rec.Body.String())
	}
	failed := failedList[0].(map[string]any)
	if failed["id"] != failedDraftID || failed["error"] == "" {
		t.Errorf("failed draft = %v", failed)
	}
	// Manual delete of a failed draft works.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/drafts/"+failedDraftID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete failed draft status=%d", rec.Code)
	}
	// Manual publish of a scheduled draft publishes immediately and removes it.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{
		"content": "publish early", "scheduled_at": cur.Add(time.Hour).Format(time.RFC3339),
	}, aliceToken)
	earlyID := out["draft"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts/"+earlyID+"/publish", nil, aliceToken)
	if rec.Code != http.StatusCreated || out["post"].(map[string]any)["content"] != "publish early" {
		t.Errorf("manual publish scheduled: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Persistence round-trip.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/drafts", map[string]any{"content": "persist me"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create persist draft: status=%d", rec.Code)
	}
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	drafts := reloaded.ListDrafts(aliceID)
	if len(drafts) != 1 || drafts[0].Content != "persist me" || drafts[0].Status != "draft" {
		t.Errorf("reloaded drafts = %+v", drafts)
	}
}
