package api_test

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestTimelineMultiProtocolAndViews(t *testing.T) {
	h, st := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "Native post"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("native post status=%d", rec.Code)
	}
	for i, proto := range []model.Protocol{
		model.ProtocolActivityPub, model.ProtocolNostr, model.ProtocolATProto, model.ProtocolRSS, model.ProtocolAtom,
	} {
		id := model.NewID("post")
		p := &model.Post{
			ID:         id,
			Author:     model.Author{Protocol: proto, ID: "author-" + string(proto), Handle: "@seed@" + string(proto) + ".example", DisplayName: string(proto), Instance: string(proto) + ".example"},
			Content:    "seed " + string(proto),
			Visibility: model.VisibilityPublic,
			CreatedAt:  now.Add(time.Duration(i+1) * time.Second),
			Source: model.Source{
				Protocol: proto, CanonicalObjectID: id, SourceObjectID: string(proto) + ":1",
				SourceAuthorID: "author-" + string(proto), SourceInstance: string(proto) + ".example",
				OriginalTimestamp: now, ReceivedTimestamp: now,
			},
		}
		if err := st.CreatePost(p); err != nil {
			t.Fatalf("seed %s post: %v", proto, err)
		}
	}

	// Multi-protocol filter on the federation timeline.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&protocols=nostr,activitypub&limit=50", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("multi-protocol timeline: status=%d body=%s", rec.Code, rec.Body.String())
	}
	got := map[string]bool{}
	for _, raw := range out["posts"].([]any) {
		got[raw.(map[string]any)["source"].(map[string]any)["protocol"].(string)] = true
	}
	if !got["nostr"] || !got["activitypub"] || len(got) != 2 {
		t.Errorf("filtered protocols = %v, want nostr+activitypub only", got)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&protocols=KNOTIA,rss,atom", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Fatalf("multi-protocol timeline #2: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{"invalid", ",,", "nostr,bogus"} {
		rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=global&protocols="+bad, nil)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("protocols=%q status=%d, want 400", bad, rec.Code)
		}
	}

	// Saved views: auth required.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated list views status=%d, want 401", rec.Code)
	}
	// Validation errors.
	badBodies := []map[string]any{
		{"name": "", "protocols": []string{"nostr"}},
		{"name": "x", "protocols": []string{}},
		{"name": "x", "protocols": []string{"matrix"}},
		{"name": "x", "protocols": []string{"nostr", "bogus"}},
	}
	for i, body := range badBodies {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad view #%d status=%d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}

	// Create a view; protocols are normalized/deduplicated in order.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", map[string]any{
		"name": "Tech Mix", "protocols": []string{"Nostr", "activitypub", "rss", "nostr"},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create view: status=%d body=%s", rec.Code, rec.Body.String())
	}
	view := out["view"].(map[string]any)
	viewID := view["id"].(string)
	if view["name"] != "Tech Mix" || view["account_id"] != aliceID {
		t.Errorf("view = %v", view)
	}
	protos := view["protocols"].([]any)
	if len(protos) != 3 || protos[0] != "nostr" || protos[1] != "activitypub" || protos[2] != "rss" {
		t.Errorf("view protocols = %v", protos)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", map[string]any{
		"name": "tech mix", "protocols": []string{"knotia"},
	}, aliceToken)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate view name status=%d, want 409", rec.Code)
	}

	// Views are per-account.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", map[string]any{
		"name": "Bob Mix", "protocols": []string{"knotia", "atproto"},
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob view status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("alice views: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["views"].([]any)[0].(map[string]any)["name"] != "Bob Mix" {
		t.Fatalf("bob views: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/timeline/views/"+viewID, nil, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign delete view status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/timeline/views/"+viewID, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated delete view status=%d, want 401", rec.Code)
	}

	// Views persist in the state snapshot.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	views := reloaded.ListTimelineViews(aliceID)
	if len(views) != 1 || views[0].Name != "Tech Mix" || len(views[0].Protocols) != 3 || views[0].Protocols[0] != model.ProtocolNostr {
		t.Errorf("reloaded views = %+v", views)
	}

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/timeline/views/"+viewID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete view status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Errorf("views after delete = %s", rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/timeline/views/"+viewID, nil, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("second delete status=%d, want 404", rec.Code)
	}
}
