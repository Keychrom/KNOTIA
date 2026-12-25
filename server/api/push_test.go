package api_test

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/settings"
)

type capturedPush struct {
	header http.Header
	body   []byte
}

func generatePushClient(t *testing.T) (p256dh, auth string, uaPriv *ecdh.PrivateKey, authBytes []byte) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate UA key: %v", err)
	}
	authBytes = make([]byte, 16)
	if _, err := rand.Read(authBytes); err != nil {
		t.Fatalf("auth: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(authBytes), priv, authBytes
}

func decryptPushBody(t *testing.T, body []byte, uaPriv *ecdh.PrivateKey, authBytes []byte) []byte {
	t.Helper()
	if len(body) <= 86 {
		t.Fatalf("push body too short: %d", len(body))
	}
	salt := body[:16]
	if rs := binary.BigEndian.Uint32(body[16:20]); rs != 4096 {
		t.Fatalf("record size = %d", rs)
	}
	if idlen := body[20]; idlen != 65 {
		t.Fatalf("idlen = %d", idlen)
	}
	asPubBytes := body[21:86]
	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatalf("ephemeral key: %v", err)
	}
	shared, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatalf("ecdh: %v", err)
	}
	uaPub := uaPriv.PublicKey().Bytes()
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdf.Key(sha256.New, shared, authBytes, string(keyInfo), 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	plain, err := gcm.Open(nil, nonce, body[86:], nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatalf("missing delimiter")
	}
	return plain[:len(plain)-1]
}

func waitForCondition(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestWebPushSubscriptionPreferencesAndDelivery(t *testing.T) {
	h, _, srv := newTestServer(t)
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")
	settingsStore, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	srv.SetSettings(settingsStore, map[string]string{
		"web_push_enabled": "true", "web_push_vapid_subject": "mailto:admin@example.test",
	}, nil)

	var mu sync.Mutex
	var received []capturedPush
	var status atomic.Int32
	status.Store(http.StatusCreated)
	pushServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, capturedPush{header: r.Header.Clone(), body: body})
		count := len(received)
		mu.Unlock()
		_ = count
		w.WriteHeader(int(status.Load()))
	}))
	defer pushServer.Close()
	receivedCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(received)
	}
	lastReceived := func() capturedPush {
		mu.Lock()
		defer mu.Unlock()
		return received[len(received)-1]
	}

	// Config requires an account and returns a usable VAPID public key.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/push/config", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated push config status=%d, want 401", rec.Code)
	}
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/push/config", nil, bobToken)
	if rec.Code != http.StatusOK || out["enabled"] != true {
		t.Fatalf("push config: status=%d body=%s", rec.Code, rec.Body.String())
	}
	publicKey, _ := out["public_key"].(string)
	if publicKey == "" || out["subject"] != "mailto:admin@example.test" {
		t.Errorf("push config = %v", out)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(publicKey); err != nil || len(raw) != 65 {
		t.Errorf("public key invalid: len=%d err=%v", len(raw), err)
	}

	// Register a subscription and refresh idempotently.
	p256dh, auth, uaPriv, authBytes := generatePushClient(t)
	subscribe := func(endpoint string, keys map[string]string, token string) (*httptest.ResponseRecorder, map[string]any) {
		return doJSON(t, h, http.MethodPost, "/api/v1/push/subscriptions", map[string]any{
			"endpoint": endpoint, "keys": keys, "user_agent": "KNOTIA-Test/1.0",
		}, token)
	}
	rec, out = subscribe(pushServer.URL+"/sub/1", map[string]string{"p256dh": p256dh, "auth": auth}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("subscribe: status=%d body=%s", rec.Code, rec.Body.String())
	}
	subID := out["subscription"].(map[string]any)["id"].(string)
	rec, out = subscribe(pushServer.URL+"/sub/1", map[string]string{"p256dh": p256dh, "auth": auth}, bobToken)
	if rec.Code != http.StatusCreated || out["subscription"].(map[string]any)["id"] != subID || out["count"].(float64) != 1 {
		t.Fatalf("duplicate subscribe = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := subscribe("http://example.com/sub", map[string]string{"p256dh": p256dh, "auth": auth}, bobToken); rec.Code != http.StatusBadRequest {
		t.Errorf("remote http endpoint status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
	if rec, _ := subscribe(pushServer.URL+"/bad", map[string]string{"p256dh": "not-a-key", "auth": auth}, bobToken); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid p256dh status=%d, want 400", rec.Code)
	}

	// Ownership: another account cannot delete Bob's subscription.
	p256dh2, auth2, _, _ := generatePushClient(t)
	rec, out = subscribe(pushServer.URL+"/sub/2", map[string]string{"p256dh": p256dh2, "auth": auth2}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second subscribe: %d %s", rec.Code, rec.Body.String())
	}
	sub2ID := out["subscription"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/push/subscriptions/"+sub2ID, nil, aliceToken); rec.Code != http.StatusNotFound {
		t.Errorf("foreign delete status=%d, want 404", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/push/subscriptions/"+sub2ID, nil, bobToken); rec.Code != http.StatusNoContent {
		t.Errorf("own delete status=%d, want 204", rec.Code)
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/push/subscriptions", nil, bobToken); rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Errorf("sub list after delete = %v", out)
	}

	// Preferences default to all enabled and validate keys.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/push/preferences", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("get prefs: %d", rec.Code)
	}
	types := out["types"].(map[string]any)
	if len(types) != 11 || types["like"] != true || types["reply"] != true || types["login_alert"] != true {
		t.Errorf("default prefs = %v", types)
	}
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/push/preferences", map[string]any{"types": map[string]bool{"like": false}}, bobToken)
	if rec.Code != http.StatusOK || out["types"].(map[string]any)["like"] != false || out["types"].(map[string]any)["reply"] != true {
		t.Fatalf("update prefs = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/push/preferences", map[string]any{"types": map[string]bool{"bogus": true}}, bobToken); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown pref status=%d, want 400", rec.Code)
	}

	// Test notification is encrypted and delivered with VAPID headers.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/push/test", nil, bobToken)
	if rec.Code != http.StatusOK || out["sent"].(float64) != 1 || out["failed"].(float64) != 0 || out["removed"].(float64) != 0 {
		t.Fatalf("push test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if receivedCount() != 1 {
		t.Fatalf("mock push server received %d requests, want 1", receivedCount())
	}
	first := lastReceived()
	if first.header.Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("Content-Encoding = %q", first.header.Get("Content-Encoding"))
	}
	if authz := first.header.Get("Authorization"); !strings.HasPrefix(authz, "vapid t=") || !strings.Contains(authz, ", k="+publicKey) {
		t.Errorf("Authorization = %q", authz)
	}
	var testPayload map[string]any
	if err := json.Unmarshal(decryptPushBody(t, first.body, uaPriv, authBytes), &testPayload); err != nil {
		t.Fatalf("decode test payload: %v", err)
	}
	if testPayload["title"] != "KNOTIA テスト通知" || testPayload["url"] != "/?view=notifications" {
		t.Errorf("test payload = %v", testPayload)
	}

	// Notification push respects preferences: like is disabled, so liking Bob's
	// post produces no push; enabling it delivers a decrypted like message.
	postSeq := 0
	createPost := func() string {
		postSeq++
		rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": fmt.Sprintf("push target %d", postSeq)}, bobToken)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
		}
		return out["post"].(map[string]any)["id"].(string)
	}
	postID := createPost()
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/like", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("alice like: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(250 * time.Millisecond)
	if receivedCount() != 1 {
		t.Fatalf("like push should be suppressed by preference, got %d requests", receivedCount())
	}
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/push/preferences", map[string]any{"types": map[string]bool{"like": true}}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("enable like pref: %d", rec.Code)
	}
	postID2 := createPost()
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID2+"/like", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("alice like 2: %d %s", rec.Code, rec.Body.String())
	}
	if !waitForCondition(3*time.Second, func() bool { return receivedCount() >= 2 }) {
		t.Fatalf("like notification push not delivered (received %d)", receivedCount())
	}
	var likePayload map[string]any
	if err := json.Unmarshal(decryptPushBody(t, lastReceived().body, uaPriv, authBytes), &likePayload); err != nil {
		t.Fatalf("decode like payload: %v", err)
	}
	body, _ := likePayload["body"].(string)
	if likePayload["title"] != "KNOTIA" || !strings.Contains(body, "いいねしました") || likePayload["url"] != "/?view=notifications" {
		t.Errorf("like payload = %v", likePayload)
	}

	// A gone endpoint (410) removes the subscription and reports the removal.
	status.Store(http.StatusGone)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/push/test", nil, bobToken)
	if rec.Code != http.StatusOK || out["sent"].(float64) != 0 || out["failed"].(float64) != 1 || out["removed"].(float64) != 1 {
		t.Fatalf("gone push test: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/push/subscriptions", nil, bobToken); out["count"].(float64) != 0 {
		t.Errorf("subscription should be removed after 410: %s", rec.Body.String())
	}
	status.Store(http.StatusCreated)

	// Disabling the instance setting blocks subscriptions, config and tests.
	if err := settingsStore.Replace(map[string]string{"web_push_enabled": "false"}); err != nil {
		t.Fatalf("replace settings: %v", err)
	}
	if rec, out := doJSON(t, h, http.MethodGet, "/api/v1/push/config", nil, bobToken); rec.Code != http.StatusOK || out["enabled"] != false {
		t.Errorf("disabled config = %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := subscribe(pushServer.URL+"/sub/3", map[string]string{"p256dh": p256dh, "auth": auth}, bobToken); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "push_disabled" {
		t.Errorf("subscribe while disabled: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/push/test", nil, bobToken); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "push_disabled" {
		t.Errorf("test while disabled: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
