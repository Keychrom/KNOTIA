package api_test

import (
	"bufio"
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

const testPassword = "correct-horse-battery"

func newTestHandler(t *testing.T) (http.Handler, *store.Memory) {
	t.Helper()
	h, st, _ := newTestServer(t)
	return h, st
}

func newTestServer(t *testing.T) (http.Handler, *store.Memory, *api.Server) {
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
	return srv.Handler(), st, srv
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, token ...string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	headers := map[string]string{}
	if len(token) > 0 && token[0] != "" {
		headers["Authorization"] = "Bearer " + token[0]
	}
	return doJSONHeaders(t, h, method, path, body, headers)
}

func doJSONHeaders(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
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
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

// adminReauth fetches a step-up token for the signed-in admin account.
func adminReauth(t *testing.T, h http.Handler, adminToken string) string {
	t.Helper()
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/admin/reauth", map[string]any{"password": testPassword}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin reauth: status=%d body=%s", rec.Code, rec.Body.String())
	}
	tok, _ := out["reauth_token"].(string)
	if tok == "" {
		t.Fatalf("admin reauth: missing token in %s", rec.Body.String())
	}
	return tok
}

// doAdminReauthJSON sends an admin request with Authorization and
// X-Admin-Reauth headers.
func doAdminReauthJSON(t *testing.T, h http.Handler, method, path string, body any, adminToken, reauthToken string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return doJSONHeaders(t, h, method, path, body, map[string]string{
		"Authorization": "Bearer " + adminToken,
		"X-Admin-Reauth": reauthToken,
	})
}

func registerAccount(t *testing.T, h http.Handler, username string) (id, token string, account map[string]any) {
	t.Helper()
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": username,
		"password": testPassword,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register %s: status=%d body=%s", username, rec.Code, rec.Body.String())
	}
	acc, _ := out["account"].(map[string]any)
	id, _ = acc["id"].(string)
	token, _ = out["token"].(string)
	if id == "" || token == "" {
		t.Fatalf("register %s: missing id/token in %s", username, rec.Body.String())
	}
	return id, token, acc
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

func TestAuthLifecycleAndOwnership(t *testing.T) {
	h, _ := newTestHandler(t)

	// Registration signs in and makes the first account admin.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "alice", "display_name": "Alice", "password": testPassword,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status=%d body=%s", rec.Code, rec.Body.String())
	}
	acc := out["account"].(map[string]any)
	aliceID := acc["id"].(string)
	aliceToken := out["token"].(string)
	if acc["handle"] != "@alice@social.example" || acc["role"] != model.RoleAdmin {
		t.Errorf("registered account = %v", acc)
	}
	if !strings.HasPrefix(aliceToken, "ks_") {
		t.Errorf("session token = %q", aliceToken)
	}
	var gotCookie bool
	for _, c := range rec.Result().Cookies() {
		if c.Name == "knotia_session" && c.Value == aliceToken && c.HttpOnly {
			gotCookie = true
		}
	}
	if !gotCookie {
		t.Errorf("session cookie not set")
	}

	// Second account is a regular user.
	_, bobToken, bobAcc := registerAccount(t, h, "bob")
	bobID := bobAcc["id"].(string)
	if bobAcc["role"] != model.RoleUser {
		t.Errorf("second account role = %v, want user", bobAcc["role"])
	}

	// Weak password and duplicates are rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{"username": "carol", "password": "short"})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Errorf("weak password: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{"username": "alice", "password": testPassword})
	if rec.Code != http.StatusConflict || errorCode(t, out) != "conflict" {
		t.Errorf("duplicate register: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// /auth/me requires authentication.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil)
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "unauthorized" {
		t.Errorf("me without token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, aliceToken)
	if rec.Code != http.StatusOK || out["id"] != aliceID {
		t.Errorf("me with token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Cookie session also works.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: "knotia_session", Value: aliceToken})
	cookieRec := httptest.NewRecorder()
	h.ServeHTTP(cookieRec, req)
	if cookieRec.Code != http.StatusOK || !strings.Contains(cookieRec.Body.String(), aliceID) {
		t.Errorf("me with cookie: status=%d body=%s", cookieRec.Code, cookieRec.Body.String())
	}

	// Login: wrong password fails, correct password issues a session.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "alice", "password": "wrong-password"})
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
		t.Errorf("bad login: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "alice", "password": testPassword})
	if rec.Code != http.StatusOK || out["token"] == "" {
		t.Fatalf("login: status=%d body=%s", rec.Code, rec.Body.String())
	}
	loginToken := out["token"].(string)

	// Writes require authentication and ownership.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"account_id": aliceID, "content": "anon"})
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "unauthorized" {
		t.Errorf("anonymous post: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"account_id": aliceID, "content": "as alice"}, bobToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Errorf("post as other account: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "as bob"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Errorf("post as self: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if post := out["post"].(map[string]any); post["author"].(map[string]any)["id"] != bobID {
		t.Errorf("default account_id did not use current account: %v", post["author"])
	}

	// Logout invalidates the session token.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, loginToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("logout status = %d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, loginToken)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("me after logout: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// API tokens: create, list, authenticate, revoke.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "ci"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	apiToken := out["token"].(string)
	if !strings.HasPrefix(apiToken, "knotia_") {
		t.Errorf("api token = %q", apiToken)
	}
	tokenID := out["token_info"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/tokens", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("list tokens: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "via api token"}, apiToken)
	if rec.Code != http.StatusCreated {
		t.Errorf("post via api token: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/tokens/"+tokenID, nil, bobToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("revoke token status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "revoked"}, apiToken)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("post via revoked token: status=%d", rec.Code)
	}
}

func TestPostLifecycle(t *testing.T) {
	h, _ := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID,
		"content":    "Hello, Social Web!",
	}, aliceToken)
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

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("timeline status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusOK || out["id"] != postID {
		t.Errorf("get post status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/search?q=social", nil)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("search status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "   "}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty post status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "hi"}, "ks_unknown-token")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unknown token status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Delete by non-owner is forbidden; by owner succeeds.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID, map[string]any{"account_id": bobID}, bobToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Errorf("delete non-owner: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/posts/"+postID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete owner status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/posts/"+postID, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("get deleted post status = %d", rec.Code)
	}
}

func TestInteractionsAndNotifications(t *testing.T) {
	h, _ := newTestHandler(t)
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	_, created := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"account_id": aliceID, "content": "今日はいい天気！",
	}, aliceToken)
	postID := created["post"].(map[string]any)["id"].(string)

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"account_id": bobID, "content": "本当にいい天気だね！",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply status=%d body=%s", rec.Code, rec.Body.String())
	}
	replyPost := out["post"].(map[string]any)
	if replyPost["in_reply_to"] != postID || replyPost["visibility"] != "public" {
		t.Errorf("reply = %v", replyPost)
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/like", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("like status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["summary"].(map[string]any)["likes"].(float64) != 1 {
		t.Errorf("likes summary = %v", out["summary"])
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/react", map[string]any{"emoji": "👍"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("react status=%d body=%s", rec.Code, rec.Body.String())
	}
	emojis := out["summary"].(map[string]any)["emojis"].(map[string]any)
	if emojis["👍"].(float64) != 1 {
		t.Errorf("emoji summary = %v", out["summary"])
	}

	// Notifications require auth and are scoped to the current account.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications?account_id="+aliceID, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("notifications without auth: status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications?account_id="+aliceID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("notifications of another account: status=%d", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 3 {
		t.Fatalf("notifications status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/notifications/read", nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("mark read status = %d", rec.Code)
	}

	// Timeline is newest first: reply before parent.
	_, out = doJSON(t, h, http.MethodGet, "/api/v1/timeline", nil)
	if len(out["posts"].([]any)) != 2 {
		t.Errorf("timeline = %v", out["posts"])
	}
}

func TestPrivacyRefusalOnFanOutAndReplyClamp(t *testing.T) {
	h, st := newTestHandler(t)
	accountID, token, _ := registerAccount(t, h, "suiren")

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
		"account_id": accountID, "content": "followers only", "visibility": "followers",
	}, token)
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

	_, bobToken, _ := registerAccount(t, h, "bob")
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{
		"content": "public reply", "visibility": "public",
	}, bobToken)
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
	if first := caps[0].(map[string]any); first["protocol"] != "knotia" {
		t.Errorf("first protocol = %v, want knotia", first["protocol"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/posts/urn:knotia:post:missing", nil)
	if rec.Code != http.StatusNotFound || errorCode(t, out) != "not_found" {
		t.Errorf("missing post: status=%d body=%s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/accounts", strings.NewReader("{not json"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("malformed JSON status = %d", rec.Code)
	}

	rec, out = doJSON(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK || out["status"] != "ok" {
		t.Errorf("health: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRealtimeStream(t *testing.T) {
	h, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/stream")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream status=%d content-type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(resp.Body)
	gotHello := false
	for i := 0; i < 10; i++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream: %v", err)
		}
		if strings.HasPrefix(line, "event: hello") {
			gotHello = true
			break
		}
	}
	if !gotHello {
		t.Errorf("did not receive hello event")
	}
}
