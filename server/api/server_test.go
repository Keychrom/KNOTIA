package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func newTestHandler(t *testing.T) (http.Handler, *store.Memory) {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(activitypub.New(), nostr.New(), atproto.New())
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	return srv.Handler(), st
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func errorCode(t *testing.T, out map[string]any) string {
	t.Helper()
	e, ok := out["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error object in response: %v", out)
	}
	code, _ := e["code"].(string)
	return code
}

func TestAccountAndPostLifecycle(t *testing.T) {
	h, _ := newTestHandler(t)

	rec, acc := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username":     "suiren",
		"display_name": "Suiren",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create account status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if acc["handle"] != "@suiren@social.example" {
		t.Errorf("handle = %v", acc["handle"])
	}
	accountID, _ := acc["id"].(string)
	if !strings.HasPrefix(accountID, "urn:knotia:user:") {
		t.Errorf("account id = %q", accountID)
	}
	if linked, ok := acc["linked_identities"].([]any); !ok || len(linked) != 0 {
		t.Errorf("linked_identities = %v, want empty array", acc["linked_identities"])
	}

	// List accounts includes the linked identities of the new account.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("list accounts: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Duplicate username.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "suiren"})
	if rec.Code != http.StatusConflict || errorCode(t, out) != "conflict" {
		t.Errorf("duplicate account: status=%d code=%s", rec.Code, errorCode(t, out))
	}

	// Invalid username.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "a"})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("invalid username: status=%d code=%s", rec.Code, errorCode(t, out))
	}

	// Create a post.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": accountID,
		"content":    "Hello, Social Web!",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post status = %d, body = %s", rec.Code, rec.Body.String())
	}
	post := out["post"].(map[string]any)
	postID := post["id"].(string)
	if !strings.HasPrefix(postID, "urn:knotia:post:") {
		t.Errorf("post id = %q", postID)
	}
	source := post["source"].(map[string]any)
	if source["protocol"] != "knotia" || source["canonical_object_id"] != postID {
		t.Errorf("source = %v", source)
	}

	// Timeline.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("timeline status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Get post.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusOK || out["id"] != postID {
		t.Errorf("get post status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Search.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/search?q=social", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("search status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Empty content rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"account_id": accountID, "content": "   "})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty post status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Unknown account.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"account_id": "urn:knotia:user:nope", "content": "hi"})
	if rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Errorf("unknown account status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestInteractionsAndNotifications(t *testing.T) {
	h, _ := newTestHandler(t)

	_, alice := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "alice"})
	_, bob := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "bob"})
	aliceID := alice["id"].(string)
	bobID := bob["id"].(string)

	_, created := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID,
		"content":    "今日はいい天気！",
	})
	postID := created["post"].(map[string]any)["id"].(string)

	// Bob replies.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"account_id": bobID,
		"content":    "本当にいい天気だね！",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply status=%d body=%s", rec.Code, rec.Body.String())
	}
	replyPost := out["post"].(map[string]any)
	if replyPost["in_reply_to"] != postID || replyPost["visibility"] != "public" {
		t.Errorf("reply = %v", replyPost)
	}

	// Bob likes and reacts.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/like", map[string]any{"account_id": bobID})
	if rec.Code != http.StatusOK {
		t.Fatalf("like status=%d body=%s", rec.Code, rec.Body.String())
	}
	summary := out["summary"].(map[string]any)
	if summary["likes"].(float64) != 1 {
		t.Errorf("likes summary = %v", summary)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"account_id": bobID, "emoji": "👍"})
	if rec.Code != http.StatusOK {
		t.Fatalf("react status=%d body=%s", rec.Code, rec.Body.String())
	}
	summary = out["summary"].(map[string]any)
	emojis := summary["emojis"].(map[string]any)
	if emojis["👍"].(float64) != 1 {
		t.Errorf("emoji summary = %v", summary)
	}

	// Alice has notifications for the reply, like and reaction.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications?account_id="+aliceID, nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Fatalf("notifications status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/notifications/read", map[string]any{"account_id": aliceID})
	if rec.Code != http.StatusNoContent {
		t.Errorf("mark read status = %d", rec.Code)
	}

	// Timeline is newest first: reply before parent.
	_, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil)
	posts := out["posts"].([]any)
	if len(posts) != 2 {
		t.Fatalf("timeline len = %d, want 2", len(posts))
	}

	// Delete by non-owner is forbidden; by owner succeeds.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID, map[string]any{"account_id": bobID})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Errorf("delete non-owner: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID, map[string]any{"account_id": aliceID})
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete owner status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("get deleted post status = %d", rec.Code)
	}
}

func TestPrivacyRefusalOnFanOutAndReplyClamp(t *testing.T) {
	h, st := newTestHandler(t)
	_, acc := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "suiren"})
	accountID := acc["id"].(string)

	// Simulate verified linked identities (normally created via proof flow).
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for _, li := range []*model.LinkedIdentity{
		{ID: model.NewID("identity"), AccountID: accountID, Protocol: model.ProtocolNostr, Identifier: "npub1suiren", Verified: true, CreatedAt: now},
		{ID: model.NewID("identity"), AccountID: accountID, Protocol: model.ProtocolATProto, Identifier: "did:plc:suiren", Verified: true, CreatedAt: now},
	} {
		if err := st.AddIdentity(li); err != nil {
			t.Fatalf("add identity: %v", err)
		}
	}

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": accountID,
		"content":    "followers only",
		"visibility": "followers",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create followers post status=%d body=%s", rec.Code, rec.Body.String())
	}
	postID := out["post"].(map[string]any)["id"].(string)
	deliveries := out["deliveries"].([]any)
	refused := map[string]map[string]any{}
	for _, raw := range deliveries {
		d := raw.(map[string]any)
		if d["status"] == model.DeliveryRefused {
			refused[d["protocol"].(string)] = d
		}
	}
	for _, proto := range []string{"nostr", "atproto"} {
		d, ok := refused[proto]
		if !ok {
			t.Errorf("expected refused delivery for %s, got %v", proto, deliveries)
			continue
		}
		if !strings.Contains(d["reason"].(string), "privacy") {
			t.Errorf("%s refusal reason = %v, want privacy reason", proto, d["reason"])
		}
	}

	// Reply by another account requesting public is clamped to followers.
	_, bob := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "bob"})
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"account_id": bob["id"],
		"content":    "public reply",
		"visibility": "public",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply status=%d body=%s", rec.Code, rec.Body.String())
	}
	if vis := out["post"].(map[string]any)["visibility"]; vis != "followers" {
		t.Errorf("reply visibility = %v, want followers", vis)
	}
}

func TestCapabilitiesAndErrors(t *testing.T) {
	h, _ := newTestHandler(t)

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/capabilities", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities status = %d", rec.Code)
	}
	caps := out["capabilities"].([]any)
	if len(caps) != 4 {
		t.Fatalf("capabilities len = %d, want 4", len(caps))
	}
	first := caps[0].(map[string]any)
	if first["protocol"] != "knotia" {
		t.Errorf("first protocol = %v, want knotia", first["protocol"])
	}
	var atproto map[string]any
	for _, raw := range caps {
		c := raw.(map[string]any)
		if c["protocol"] == "atproto" {
			atproto = c
		}
	}
	if atproto == nil {
		t.Fatalf("atproto capabilities missing")
	}
	vis := atproto["visibilities"].([]any)
	if len(vis) != 1 || vis[0] != "public" {
		t.Errorf("atproto visibilities = %v, want [public]", vis)
	}

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/urn:knotia:post:missing", nil)
	if rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Errorf("missing post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"account_id": "x"})
	if rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Errorf("unknown account: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Malformed JSON body.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts", strings.NewReader("{not json"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("malformed JSON status = %d", rec.Code)
	}

	// Health endpoint.
	rec, out = doJSON(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK || out["status"] != "ok" {
		t.Errorf("health: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
