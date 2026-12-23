package concrnt_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	concrntadapter "github.com/knotia-project/knotia/adapters/concrnt"
	concrntsync "github.com/knotia-project/knotia/server/concrnt"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestIngestCommittedStoresPostImmediatelyAndIdempotently(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	adapter := concrntadapter.NewWithOptions(srv.Client(), srv.URL)
	mapper := interop.NewObjectMapper(clock)
	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := concrntsync.NewService(st, adapter, mapper, clock, logger)

	const ccid = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	const postKey = "cckv://" + ccid + "/concrnt.world/profiles/main/posts/commit1"
	doc := map[string]any{
		"kind": "record", "key": postKey,
		"schema":      "https://schema.concrnt.world/m/markdown.json",
		"value":       map[string]any{"body": "immediate post", "emojis": map[string]any{}},
		"author":      ccid,
		"distributes": []string{"cckv://server.example/concrnt.world/communities/arrival"},
		"createdAt":   "2026-12-24T12:00:00Z",
	}
	docRaw, _ := json.Marshal(doc)
	envelope, _ := json.Marshal(map[string]any{
		"document": string(docRaw),
		"proof":    map[string]any{"type": "concrnt-ecrecover-subkey", "signature": strings.Repeat("ab", 65)},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	post, err := svc.IngestCommitted(ctx, envelope)
	if err != nil {
		t.Fatalf("IngestCommitted: %v", err)
	}
	if post.Content != "immediate post" || post.Source.Protocol != model.ProtocolConcrnt {
		t.Errorf("post = %+v", post)
	}
	stored, err := st.GetPost(post.ID)
	if err != nil {
		t.Fatalf("stored post missing: %v", err)
	}
	if stored.Community == nil || stored.Community.URI != "cckv://server.example/concrnt.world/communities/arrival" {
		t.Errorf("community = %+v", stored.Community)
	}
	again, err := svc.IngestCommitted(ctx, envelope)
	if err != nil {
		t.Fatalf("second IngestCommitted: %v", err)
	}
	if again.ID != post.ID {
		t.Errorf("idempotent post ID = %q, want %q", again.ID, post.ID)
	}
	if len(st.ListTimeline(0, model.ProtocolConcrnt)) != 1 {
		t.Errorf("concrnt timeline count = %d, want 1", len(st.ListTimeline(0, model.ProtocolConcrnt)))
	}
}

func TestRemoveCommittedSoftDeletesLocalCopy(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	adapter := concrntadapter.NewWithOptions(srv.Client(), srv.URL)
	mapper := interop.NewObjectMapper(clock)
	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := concrntsync.NewService(st, adapter, mapper, clock, logger)

	const ccid = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	const postKey = "cckv://" + ccid + "/concrnt.world/profiles/main/posts/commit-del"
	recordDoc, _ := json.Marshal(map[string]any{
		"kind": "record", "key": postKey,
		"schema":      "https://schema.concrnt.world/m/markdown.json",
		"value":       map[string]any{"body": "to delete", "emojis": map[string]any{}},
		"author":      ccid,
		"distributes": []string{"cckv://server.example/concrnt.world/communities/arrival"},
		"createdAt":   "2026-12-26T12:00:00Z",
	})
	recordEnv, _ := json.Marshal(map[string]any{
		"document": string(recordDoc),
		"proof":    map[string]any{"type": "concrnt-ecrecover-direct", "signature": strings.Repeat("ab", 65)},
	})
	post, err := svc.IngestCommitted(context.Background(), recordEnv)
	if err != nil {
		t.Fatalf("IngestCommitted: %v", err)
	}
	deleteDoc, _ := json.Marshal(map[string]any{
		"kind": "delete", "author": ccid,
		"schema": "https://schema.concrnt.net/delete.json", "value": postKey,
	})
	deleteEnv, _ := json.Marshal(map[string]any{
		"document": string(deleteDoc),
		"proof":    map[string]any{"type": "concrnt-ecrecover-direct", "signature": strings.Repeat("ab", 65)},
	})
	removed, err := svc.RemoveCommitted(context.Background(), deleteEnv)
	if err != nil {
		t.Fatalf("RemoveCommitted: %v", err)
	}
	if removed == nil || removed.ID != post.ID {
		t.Errorf("removed = %+v, want post %s", removed, post.ID)
	}
	stored, err := st.GetPost(post.ID)
	if err != nil || !stored.Deleted {
		t.Errorf("local Concrnt copy should be soft-deleted: %+v err=%v", stored, err)
	}
	if len(st.ListTimeline(0, model.ProtocolConcrnt)) != 0 {
		t.Errorf("deleted Concrnt copy should not appear in timeline")
	}
}
