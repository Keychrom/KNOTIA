package api_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestEmailDigestAndTestSend(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	srv, h, st, advance := newEmailTestEnv(t, smtpSrv.port())
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	bobHandle := bobAcc["handle"].(string)
	_, carolToken, _ := registerAccount(t, h, "carol")

	// Test email requires a verified email address.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/test", nil, carolToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "email_not_verified" {
		t.Fatalf("test email without email: %d %s", rec.Code, rec.Body.String())
	}

	// Register and verify bob's email address.
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("set email: %d %s", rec.Code, rec.Body.String())
	}
	verifyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	_, verifyBody := decodeMailBody(t, verifyMsg.Data)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": extractCode(t, verifyBody)}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("verify email: %d %s", rec.Code, rec.Body.String())
	}

	// Default preferences report instant delivery and available options.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email/preferences", nil, bobToken)
	if rec.Code != http.StatusOK || out["frequency"] != "instant" {
		t.Fatalf("default prefs: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := out["options"].([]any); !ok {
		t.Fatalf("prefs options missing: %s", rec.Body.String())
	}

	// Test email is delivered synchronously and reported.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/test", nil, bobToken)
	if rec.Code != http.StatusOK || out["status"] != "sent" || out["to"] != "bob@example.com" {
		t.Fatalf("send test email: %d %s", rec.Code, rec.Body.String())
	}
	testMsg := smtpSrv.waitMessage(t, 3*time.Second)
	testHeaders, testBody := decodeMailBody(t, testMsg.Data)
	if !strings.Contains(testHeaders["subject"], "テストメール") || !strings.Contains(testBody, "テストメール") {
		t.Fatalf("test email = headers=%v body=%q", testHeaders, testBody)
	}

	// Validation.
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"frequency": "weekly"}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("invalid frequency: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("empty update: %d %s", rec.Code, rec.Body.String())
	}

	// Frequency-only update keeps notification types.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"frequency": "hourly"}, bobToken)
	if rec.Code != http.StatusOK || out["frequency"] != "hourly" {
		t.Fatalf("set hourly: %d %s", rec.Code, rec.Body.String())
	}
	if types := out["types"].(map[string]any); types["follow"] != true || types["like"] != false {
		t.Fatalf("frequency update changed types: %v", types)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusOK || out["frequency"] != "hourly" {
		t.Fatalf("email status frequency: %d %s", rec.Code, rec.Body.String())
	}

	// In hourly mode follow and reply notifications are queued, not emailed.
	beforeCount := smtpSrv.messageCount()
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + bobHandle}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "digest post one"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob post: %d %s", rec.Code, rec.Body.String())
	}
	firstPostID := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+firstPostID+"/reply", map[string]any{"content": "digest reply secret"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(300 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCount {
		t.Fatalf("digest notifications sent immediately: %d -> %d", beforeCount, after)
	}

	// Pending digest entries persist in the snapshot.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if recLoaded, ok := loaded.GetAccountEmail(bobID); !ok || recLoaded.Frequency != "hourly" || len(recLoaded.DigestQueue) != 2 {
		t.Fatalf("reloaded email digest state = %+v ok=%v", recLoaded, ok)
	}

	// Not due before one hour.
	advance(59 * time.Minute)
	srv.ProcessDueEmailDigests(context.Background())
	time.Sleep(200 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCount {
		t.Fatalf("digest sent before window: %d -> %d", beforeCount, after)
	}

	// After one hour one combined email is delivered.
	advance(2 * time.Minute)
	srv.ProcessDueEmailDigests(context.Background())
	digestMsg := smtpSrv.waitMessage(t, 3*time.Second)
	digestHeaders, digestBody := decodeMailBody(t, digestMsg.Data)
	if digestMsg.To != "bob@example.com" || !strings.Contains(digestHeaders["subject"], "通知まとめ（2件）") {
		t.Fatalf("digest email = to=%s headers=%v", digestMsg.To, digestHeaders)
	}
	if !strings.Contains(digestBody, "フォローされました") || !strings.Contains(digestBody, "返信しました") || !strings.Contains(digestBody, "/?view=notifications") {
		t.Fatalf("digest body missing summaries: %q", digestBody)
	}
	if strings.Contains(digestBody, "digest reply secret") {
		t.Fatalf("digest body leaked post content: %q", digestBody)
	}
	if recAfter, _ := st.GetAccountEmail(bobID); len(recAfter.DigestQueue) != 0 || recAfter.DigestLastSentAt == nil {
		t.Fatalf("digest queue not cleared: %+v", recAfter)
	}

	// Daily mode waits 24 hours; login alerts still arrive immediately.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"frequency": "daily"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set daily: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "digest post two"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second bob post: %d %s", rec.Code, rec.Body.String())
	}
	secondPostID := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+secondPostID+"/reply", map[string]any{"content": "daily reply secret"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("second reply: %d %s", rec.Code, rec.Body.String())
	}
	beforeDaily := smtpSrv.messageCount()
	advance(12 * time.Hour)
	srv.ProcessDueEmailDigests(context.Background())
	time.Sleep(200 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeDaily {
		t.Fatalf("daily digest sent early: %d -> %d", beforeDaily, after)
	}

	// Login alert bypasses digest mode.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusOK {
		t.Fatalf("login bob: %d %s", rec.Code, rec.Body.String())
	}
	loginMsg := smtpSrv.waitMessage(t, 3*time.Second)
	loginHeaders, _ := decodeMailBody(t, loginMsg.Data)
	if !strings.Contains(loginHeaders["subject"], "ログイン通知") {
		t.Fatalf("login alert subject = %q", loginHeaders["subject"])
	}
	if after := smtpSrv.messageCount(); after != beforeDaily+1 {
		t.Fatalf("unexpected mail count after login alert: %d (want %d)", after, beforeDaily+1)
	}

	// After 24 hours the daily digest is delivered as one message.
	advance(13 * time.Hour)
	srv.ProcessDueEmailDigests(context.Background())
	dailyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	dailyHeaders, dailyBody := decodeMailBody(t, dailyMsg.Data)
	if !strings.Contains(dailyHeaders["subject"], "通知まとめ（1件）") || !strings.Contains(dailyBody, "返信しました") {
		t.Fatalf("daily digest = headers=%v body=%q", dailyHeaders, dailyBody)
	}
	if strings.Contains(dailyBody, "daily reply secret") {
		t.Fatalf("daily digest leaked content: %q", dailyBody)
	}

	// Switching back to instant flushes queued notifications on the next run.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"frequency": "hourly"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set hourly again: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "digest post three"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("third bob post: %d %s", rec.Code, rec.Body.String())
	}
	thirdPostID := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+thirdPostID+"/reply", map[string]any{"content": "instant flush"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("third reply: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"frequency": "instant"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("back to instant: %d %s", rec.Code, rec.Body.String())
	}
	srv.ProcessDueEmailDigests(context.Background())
	flushMsg := smtpSrv.waitMessage(t, 3*time.Second)
	flushHeaders, flushBody := decodeMailBody(t, flushMsg.Data)
	if !strings.Contains(flushHeaders["subject"], "通知まとめ（1件）") || !strings.Contains(flushBody, "返信しました") {
		t.Fatalf("instant flush digest = headers=%v body=%q", flushHeaders, flushBody)
	}
}
