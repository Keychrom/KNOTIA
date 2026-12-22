package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/store"
)

func TestEditWindowPolicy(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	srv.SetEditWindow(time.Hour)
	h := srv.Handler()
	_, token, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "old"}, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	oldID := out["post"].(map[string]any)["id"].(string)
	oldPost, err := st.GetPost(oldID)
	if err != nil {
		t.Fatalf("GetPost: %v", err)
	}
	oldPost.CreatedAt = now.Add(-2 * time.Hour)
	if err := st.SavePost(oldPost); err != nil {
		t.Fatalf("SavePost: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+oldID, map[string]any{"content": "too late"}, token)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("edit expired post status=%d body=%s, want 403", rec.Code, rec.Body.String())
	}
	errObj, _ := out["error"].(map[string]any)
	if errObj["code"] != "edit_window_expired" {
		t.Errorf("error = %v, want edit_window_expired", out["error"])
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "fresh"}, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create fresh post: status=%d", rec.Code)
	}
	freshID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/posts/"+freshID, map[string]any{"content": "edited in time"}, token)
	if rec.Code != http.StatusOK || out["post"].(map[string]any)["content"] != "edited in time" {
		t.Errorf("edit within window: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
