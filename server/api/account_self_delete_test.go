package api_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestSelfDeleteAccount(t *testing.T) {
	h, st, _ := newTestServer(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	// Bob has a profile, a post and an API token before deleting the account.
	rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/accounts/me", map[string]any{
		"display_name": "Bob Self Delete",
		"bio":          "bio before delete",
		"links":        []map[string]any{{"label": "Site", "url": "https://bob.example"}},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update profile: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "bob post stays"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "delete-test"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	apiToken, _ := out["token"].(string)
	if apiToken == "" {
		t.Fatalf("token missing: %s", rec.Body.String())
	}

	// Wrong confirmation and wrong password are rejected without deleting.
	if rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": testPassword, "confirm": "not-bob"}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("wrong confirm: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": testPassword}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("missing confirm: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": "wrong-password", "confirm": "bob"}, bobToken); rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
		t.Fatalf("wrong password: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("bob should still be active: %d", rec.Code)
	}

	// The last remaining admin cannot delete their own account.
	if rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": testPassword, "confirm": "alice"}, aliceToken); rec.Code != http.StatusConflict || errorCode(t, out) != "last_admin" {
		t.Fatalf("last admin self-delete: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("alice should still be active: %d", rec.Code)
	}

	// Bob deletes their own account.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": testPassword, "confirm": "Bob"}, bobToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("self delete: %d %s", rec.Code, rec.Body.String())
	}

	// Sessions, API tokens and login are no longer usable.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session after delete: %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, apiToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old API token after delete: %d", rec.Code)
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusForbidden || errorCode(t, out) != "account_disabled" {
		t.Fatalf("login after delete: %d %s", rec.Code, rec.Body.String())
	}

	// Profile is anonymized while the account row and posts remain.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+bobID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get deleted account: %d %s", rec.Code, rec.Body.String())
	}
	if out["display_name"] != "削除済みユーザー" || out["disabled"] != true {
		t.Fatalf("deleted account view = %s", rec.Body.String())
	}
	if out["bio"] != nil && out["bio"] != "" {
		t.Fatalf("deleted account bio = %v", out["bio"])
	}
	if links, ok := out["links"].([]any); ok && len(links) > 0 {
		t.Fatalf("deleted account links = %v", links)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get post after delete: %d %s", rec.Code, rec.Body.String())
	}
	if author := out["author"].(map[string]any); author["display_name"] != "削除済みユーザー" {
		t.Fatalf("post author after delete = %v", author)
	}

	// The deletion is audited.
	audited := false
	for _, entry := range st.ListAuditForTarget("account", bobID, 20) {
		if entry.Action == "account.self_delete" && entry.Detail == "username=bob" {
			audited = true
		}
	}
	if !audited {
		t.Fatalf("account.self_delete audit entry missing")
	}

	// Anonymized state survives a snapshot round-trip.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	reloaded, err := loaded.GetAccount(bobID)
	if err != nil || !reloaded.Disabled || reloaded.DisplayName != "削除済みユーザー" {
		t.Fatalf("reloaded deleted account = %+v err=%v", reloaded, err)
	}
}

func TestSelfDeleteRateLimit(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, _, _ = registerAccount(t, h, "alice")
	_, daveToken, _ := registerAccount(t, h, "dave")

	// Five failed attempts are allowed; the sixth is rate-limited.
	for i := 0; i < 5; i++ {
		rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": "wrong-password", "confirm": "dave"}, daveToken)
		if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
			t.Fatalf("attempt %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec, out := doJSON(t, h, http.MethodDelete, "/api/v1/accounts/me", map[string]any{"password": testPassword, "confirm": "dave"}, daveToken)
	if rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limited attempt: %d %s", rec.Code, rec.Body.String())
	}
	// The account still works with its session.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, daveToken); rec.Code != http.StatusOK {
		t.Fatalf("dave should still be active: %d", rec.Code)
	}
}
