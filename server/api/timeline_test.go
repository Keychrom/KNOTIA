package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestTimelineScopesTrendsAndStats(t *testing.T) {
	h, _ := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	_, carolToken, _ := registerAccount(t, h, "carol")

	post := func(token, content string, tags []map[string]any) {
		t.Helper()
		body := map[string]any{"content": content}
		if tags != nil {
			body["tags"] = tags
		}
		if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", body, token); rec.Code != http.StatusCreated {
			t.Fatalf("post %q: status=%d body=%s", content, rec.Code, rec.Body.String())
		} else {
			_ = out
		}
	}
	post(aliceToken, "Hello #KNOTIA", []map[string]any{{"type": "hashtag", "name": "#KNOTIA"}})
	post(bobToken, "Bob post", nil)
	post(carolToken, "Carol post", nil)

	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "@alice@social.example"}, bobToken); rec.Code != http.StatusCreated {
		t.Fatalf("follow: status=%d body=%s", rec.Code, rec.Body.String())
	} else {
		_ = out
	}

	// Home scope requires auth and contains own posts plus followed authors.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=home", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("home scope without auth: status=%d, want 401", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=home", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Fatalf("home timeline: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Carol post") {
		t.Errorf("home timeline contains unfollowed author's post")
	}

	// Local scope works without auth and contains all local posts.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=local", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Errorf("local timeline: status=%d count=%v", rec.Code, out["count"])
	}

	// Offset pagination returns has_more/total for load-more UI.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=local&limit=2&offset=0", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 || out["total"].(float64) != 3 || out["has_more"] != true {
		t.Errorf("timeline page 1: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=local&limit=2&offset=2", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 || out["has_more"] != false {
		t.Errorf("timeline page 2: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unknown scope is rejected.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline?scope=nope", nil)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("unknown scope: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Trends aggregate hashtags.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/trends", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("trends: status=%d body=%s", rec.Code, rec.Body.String())
	}
	tags, _ := out["tags"].([]any)
	if len(tags) != 1 {
		t.Fatalf("trends = %v", out["tags"])
	}
	tag := tags[0].(map[string]any)
	if tag["name"] != "#KNOTIA" || tag["count"].(float64) != 1 {
		t.Errorf("trend tag = %v", tag)
	}

	// Account stats and account posts.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("account: status=%d body=%s", rec.Code, rec.Body.String())
	}
	stats, _ := out["stats"].(map[string]any)
	if stats == nil || stats["posts"].(float64) != 1 || stats["followers"].(float64) != 1 || stats["following"].(float64) != 0 {
		t.Errorf("account stats = %v", out["stats"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID+"/posts", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("account posts: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
