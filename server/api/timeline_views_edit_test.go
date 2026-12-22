package api_test

import (
	"net/http"
	"testing"
)

func TestTimelineViewEditAndReorder(t *testing.T) {
	h, _ := newTestHandler(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	mk := func(token, name string, protocols []string) string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/timeline/views", map[string]any{
			"name": name, "protocols": protocols,
		}, token)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create view %q: status=%d body=%s", name, rec.Code, rec.Body.String())
		}
		return out["view"].(map[string]any)["id"].(string)
	}
	a := mk(aliceToken, "Alpha", []string{"nostr"})
	b := mk(aliceToken, "Beta", []string{"rss", "atom"})
	c := mk(aliceToken, "Gamma", []string{"knotia"})
	bobView := mk(bobToken, "Bob Only", []string{"atproto"})

	// Rename and change protocols.
	rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, map[string]any{
		"name": "Alpha Tech", "protocols": []string{"nostr", "activitypub", "nostr"},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch view: status=%d body=%s", rec.Code, rec.Body.String())
	}
	updated := out["view"].(map[string]any)
	if updated["name"] != "Alpha Tech" {
		t.Errorf("updated name = %v", updated["name"])
	}
	protos := updated["protocols"].([]any)
	if len(protos) != 2 || protos[0] != "nostr" || protos[1] != "activitypub" {
		t.Errorf("updated protocols = %v", protos)
	}

	// Partial update: protocols only keeps the name.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, map[string]any{
		"protocols": []string{"atproto"},
	}, aliceToken)
	if rec.Code != http.StatusOK || out["view"].(map[string]any)["name"] != "Alpha Tech" || out["view"].(map[string]any)["protocols"].([]any)[0] != "atproto" {
		t.Errorf("partial patch: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Validation and conflict.
	bad := []map[string]any{
		{},
		{"name": "   "},
		{"name": "ok", "protocols": []string{}},
		{"protocols": []string{"matrix"}},
	}
	for i, body := range bad {
		rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad patch #%d status=%d, want 400", i, rec.Code)
		}
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, map[string]any{"name": "beta"}, aliceToken)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate rename status=%d, want 409", rec.Code)
	}
	// Another account cannot edit the view; unauthenticated is rejected.
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, map[string]any{"name": "Hijack"}, bobToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign patch status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/timeline/views/"+a, map[string]any{"name": "Anon"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated patch status=%d, want 401", rec.Code)
	}

	// Reorder.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views/reorder", map[string]any{
		"ids": []string{c, a, b},
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder: status=%d body=%s", rec.Code, rec.Body.String())
	}
	views := out["views"].([]any)
	if len(views) != 3 || views[0].(map[string]any)["id"] != c || views[1].(map[string]any)["id"] != a || views[2].(map[string]any)["id"] != b {
		t.Errorf("reordered views = %v", views)
	}
	// Bob's order is unaffected by Alice's reorder.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline/views", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["views"].([]any)[0].(map[string]any)["id"] != bobView {
		t.Errorf("bob views after alice reorder: %s", rec.Body.String())
	}
	// Invalid reorder payloads.
	for i, ids := range [][]string{{c, a}, {c, a, a}, {c, a, bobView}, {}} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views/reorder", map[string]any{"ids": ids}, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad reorder #%d status=%d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/timeline/views/reorder", map[string]any{"ids": []string{c, a, b}})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated reorder status=%d, want 401", rec.Code)
	}
}
