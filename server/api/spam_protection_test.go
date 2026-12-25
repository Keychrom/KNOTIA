package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

func newSpamTestServer(t *testing.T, defaults map[string]string) (http.Handler, func(time.Duration)) {
	t.Helper()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	cfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	merged := map[string]string{
		"registration_policy":           model.RegistrationPolicyOpen,
		"edit_window":                   "",
		"cors_origin":                   "*",
		"post_rate_limit_per_hour":      "0",
		"duplicate_post_window_minutes": "0",
		"new_account_link_days":         "0",
	}
	for k, v := range defaults {
		merged[k] = v
	}
	srv.SetSettings(cfg, merged, nil)
	advance := func(d time.Duration) { now = now.Add(d) }
	return srv.Handler(), advance
}

func TestPostRateLimit(t *testing.T) {
	h, advance := newSpamTestServer(t, map[string]string{"post_rate_limit_per_hour": "2"})
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	create := func(token, content string) (*http.Response, map[string]any) {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": content}, token)
		return rec.Result(), out
	}
	// Two posts are allowed, the third is rejected with Retry-After.
	if res, out := create(bobToken, "rate one"); res.StatusCode != http.StatusCreated {
		t.Fatalf("first post: %d %v", res.StatusCode, out)
	}
	if res, out := create(bobToken, "rate two"); res.StatusCode != http.StatusCreated {
		t.Fatalf("second post: %d %v", res.StatusCode, out)
	}
	res, out := create(bobToken, "rate three")
	if res.StatusCode != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("third post: %d %s", res.StatusCode, out)
	}
	retry, err := strconv.Atoi(res.Header.Get("Retry-After"))
	if err != nil || retry < 1 || retry > 3600 {
		t.Fatalf("Retry-After = %q", res.Header.Get("Retry-After"))
	}

	// Replies share the same per-account budget.
	adminPost := func() string {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "admin parent"}, adminToken)
		if rec.Code != http.StatusCreated {
			t.Fatalf("admin parent: %d %s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	parent := adminPost()
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+parent+"/reply", map[string]any{"content": "blocked reply"}, bobToken); rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("reply over limit: %d %s", rec.Code, rec.Body.String())
	}

	// Admin roles are exempt from the limit.
	for i := 0; i < 3; i++ {
		if res, out := create(adminToken, "admin parent"); res.StatusCode != http.StatusCreated {
			t.Fatalf("admin post %d: %d %v", i, res.StatusCode, out)
		}
	}

	// After the one-hour window passes the account can post again.
	advance(time.Hour + time.Second)
	if res, out := create(bobToken, "rate three"); res.StatusCode != http.StatusCreated {
		t.Fatalf("post after window: %d %v", res.StatusCode, out)
	}
	if res, out := create(bobToken, "rate four"); res.StatusCode != http.StatusCreated {
		t.Fatalf("second post after window: %d %v", res.StatusCode, out)
	}
	if res, out := create(bobToken, "rate five"); res.StatusCode != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("post over new window: %d %s", res.StatusCode, out)
	}

	// Admin settings validate integer bounds and can disable the limit at runtime.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"post_rate_limit_per_hour": "abc"}}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("invalid int setting: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"post_rate_limit_per_hour": "10001"}}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("too large int setting: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"post_rate_limit_per_hour": "0"}}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("disable rate limit: %d %s", rec.Code, rec.Body.String())
	}
	if res, out := create(bobToken, "rate five"); res.StatusCode != http.StatusCreated {
		t.Fatalf("post after disabling limit: %d %v", res.StatusCode, out)
	}
}

func TestDuplicatePostPolicy(t *testing.T) {
	h, advance := newSpamTestServer(t, map[string]string{"duplicate_post_window_minutes": "10", "post_rate_limit_per_hour": "100"})
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	post := func(token, content, cw string) (*http.Response, map[string]any) {
		body := map[string]any{"content": content}
		if cw != "" {
			body["content_warning"] = cw
		}
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", body, token)
		return rec.Result(), out
	}
	if res, out := post(bobToken, "Repeat me", ""); res.StatusCode != http.StatusCreated {
		t.Fatalf("first post: %d %v", res.StatusCode, out)
	}
	if res, out := post(bobToken, "  repeat   ME ", ""); res.StatusCode != http.StatusConflict || errorCode(t, out) != "duplicate_post" {
		t.Fatalf("duplicate post: %d %s", res.StatusCode, out)
	}
	if res, out := post(bobToken, "Repeat me!", ""); res.StatusCode != http.StatusCreated {
		t.Fatalf("different post: %d %v", res.StatusCode, out)
	}
	// Content warnings are part of duplicate identity.
	if res, out := post(bobToken, "cw body", "first warning"); res.StatusCode != http.StatusCreated {
		t.Fatalf("cw post: %d %v", res.StatusCode, out)
	}
	if res, out := post(bobToken, "cw body", "second warning"); res.StatusCode != http.StatusCreated {
		t.Fatalf("different cw post: %d %v", res.StatusCode, out)
	}
	if res, out := post(bobToken, "cw body", "first warning"); res.StatusCode != http.StatusConflict || errorCode(t, out) != "duplicate_post" {
		t.Fatalf("duplicate cw post: %d %s", res.StatusCode, out)
	}

	// Duplicate replies are rejected too.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "admin root"}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin root: %d %s", rec.Code, rec.Body.String())
	}
	root := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+root+"/reply", map[string]any{"content": "same reply"}, bobToken); rec.Code != http.StatusCreated {
		t.Fatalf("first reply: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+root+"/reply", map[string]any{"content": "Same   reply"}, bobToken); rec.Code != http.StatusConflict || errorCode(t, out) != "duplicate_post" {
		t.Fatalf("duplicate reply: %d %s", rec.Code, rec.Body.String())
	}
	// Admin roles are exempt.
	for i := 0; i < 2; i++ {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+root+"/reply", map[string]any{"content": "admin same reply"}, adminToken)
		if rec.Code != http.StatusCreated {
			t.Fatalf("admin reply %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	// After the duplicate window the same content is accepted again.
	advance(11 * time.Minute)
	if res, out := post(bobToken, "Repeat me", ""); res.StatusCode != http.StatusCreated {
		t.Fatalf("post after window: %d %v", res.StatusCode, out)
	}

	// Turning the window off allows duplicates immediately.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"duplicate_post_window_minutes": "0"}}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("disable duplicate window: %d %s", rec.Code, rec.Body.String())
	}
	for i := 0; i < 2; i++ {
		if res, out := post(bobToken, "now allowed duplicates", ""); res.StatusCode != http.StatusCreated {
			t.Fatalf("duplicate with window disabled %d: %d %v", i, res.StatusCode, out)
		}
	}
}

func TestNewAccountLinkRestriction(t *testing.T) {
	h, advance := newSpamTestServer(t, map[string]string{"new_account_link_days": "7"})
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	create := func(token, content string) (*http.Response, map[string]any) {
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": content}, token)
		return rec.Result(), out
	}
	if res, out := create(bobToken, "visit https://example.com now"); res.StatusCode != http.StatusForbidden || errorCode(t, out) != "new_account_link_restricted" {
		t.Fatalf("new account https link: %d %v", res.StatusCode, out)
	}
	if res, out := create(bobToken, "visit www.example.com now"); res.StatusCode != http.StatusForbidden || errorCode(t, out) != "new_account_link_restricted" {
		t.Fatalf("new account www link: %d %v", res.StatusCode, out)
	}
	if res, out := create(bobToken, "no links in this post"); res.StatusCode != http.StatusCreated {
		t.Fatalf("new account plain post: %d %v", res.StatusCode, out)
	}
	// Replies are covered and admin roles are exempt.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "admin root"}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin root: %d %s", rec.Code, rec.Body.String())
	}
	root := out["post"].(map[string]any)["id"].(string)
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+root+"/reply", map[string]any{"content": "https://example.com/reply"}, bobToken); rec.Code != http.StatusForbidden || errorCode(t, out) != "new_account_link_restricted" {
		t.Fatalf("new account link reply: %d %s", rec.Code, rec.Body.String())
	}
	for i := 0; i < 2; i++ {
		if res, out := create(adminToken, "admin link https://example.com/"+strconv.Itoa(i)); res.StatusCode != http.StatusCreated {
			t.Fatalf("admin link post %d: %d %v", i, res.StatusCode, out)
		}
	}
	// Once the account is older than the restriction period links are allowed.
	advance(8 * 24 * time.Hour)
	if res, out := create(bobToken, "visit https://example.com now"); res.StatusCode != http.StatusCreated {
		t.Fatalf("older account link: %d %v", res.StatusCode, out)
	}
	// Validation and runtime disable.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"new_account_link_days": "366"}}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("too large link days: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"values": map[string]any{"new_account_link_days": "7", "duplicate_post_window_minutes": "0"}}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("settings update: %d %s", rec.Code, rec.Body.String())
	}
}
