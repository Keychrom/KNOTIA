package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type fakeConcrnt struct {
	communities []model.CommunityInfo
	committed   []byte
}

func (f *fakeConcrnt) DiscoverCommunities(ctx context.Context) ([]model.CommunityInfo, error) {
	return f.communities, nil
}

func (f *fakeConcrnt) Commit(ctx context.Context, signedDocument []byte) ([]byte, error) {
	f.committed = append([]byte(nil), signedDocument...)
	return []byte(`{"cckv":"cckv://test/posts/1","document":"{}","proof":{}}`), nil
}

func TestConcrntCommunityAPIAndTimelineFilter(t *testing.T) {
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
	fake := &fakeConcrnt{communities: []model.CommunityInfo{
		{URI: "cckv://ariake.concrnt.net/concrnt.world/communities/arrival", Protocol: model.ProtocolConcrnt, Name: "arrival lounge", Shortname: "arrival", Server: "ariake.concrnt.net"},
		{URI: "cckv://ariake.concrnt.net/concrnt.world/communities/other", Protocol: model.ProtocolConcrnt, Name: "Other", Server: "ariake.concrnt.net"},
	}}
	srv.SetConcrntService(fake)
	h := srv.Handler()
	_, token, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/concrnt/communities", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("communities: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if list := out["communities"].([]any); list[0].(map[string]any)["name"] != "arrival lounge" {
		t.Errorf("communities = %v", list)
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/concrnt/commit", map[string]any{"signed_document": map[string]any{"document": "{}"}}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated commit status=%d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/concrnt/commit", map[string]any{
		"signed_document": map[string]any{"document": "{\"kind\":\"record\"}", "proof": map[string]any{"type": "concrnt-ecrecover-direct", "signature": "aa"}},
	}, token)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("commit: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(fake.committed) == 0 || out["signed_document"] == nil {
		t.Errorf("commit not forwarded or empty response: %s", rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/concrnt/commit", map[string]any{"signed_document": json.RawMessage(`null`)}, token)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty commit status=%d, want 400", rec.Code)
	}

	// Seed two Concrnt posts in different communities and filter by community.
	arrival := fake.communities[0]
	other := fake.communities[1]
	for i, community := range []model.CommunityInfo{arrival, other} {
		p := &model.Post{
			ID: "urn:knotia:object:concrnt" + string(rune('a'+i)), Content: "post " + community.Name,
			Visibility: model.VisibilityPublic, CreatedAt: now.Add(time.Duration(i) * time.Second),
			Author:    model.Author{Protocol: model.ProtocolConcrnt, ID: "con1test", Handle: "@test@ariake.concrnt.net"},
			Source:    model.Source{Protocol: model.ProtocolConcrnt, SourceObjectID: community.URI + "/post"},
			Community: &community,
		}
		if err := st.CreatePost(p); err != nil {
			t.Fatalf("seed post: %v", err)
		}
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&protocol=concrnt&community="+arrival.URI, nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("community timeline: status=%d body=%s", rec.Code, rec.Body.String())
	}
	post := out["posts"].([]any)[0].(map[string]any)
	if post["community"].(map[string]any)["uri"] != arrival.URI {
		t.Errorf("community post = %v", post)
	}
}
