package api_test

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestEmailNotificationPreferences(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	h, st, _ := newEmailTestServer(t, smtpSrv.port())
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	bobHandle := bobAcc["handle"].(string)

	// Register and verify bob's email address.
	rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set email: %d %s", rec.Code, rec.Body.String())
	}
	verifyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	_, verifyBody := decodeMailBody(t, verifyMsg.Data)
	codeMatch := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(verifyBody)
	if len(codeMatch) < 2 {
		t.Fatalf("verification code missing: %q", verifyBody)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": codeMatch[1]}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify email: %d %s", rec.Code, rec.Body.String())
	}

	// Defaults: important events and login alerts enabled; noisy events off.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email/preferences", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("get email prefs: %d %s", rec.Code, rec.Body.String())
	}
	types := out["types"].(map[string]any)
	for _, key := range []string{"follow", "reply", "mention", "direct_message", "login_alert"} {
		if types[key] != true {
			t.Fatalf("default %s = %v, want true", key, types[key])
		}
	}
	for _, key := range []string{"like", "reaction", "repost", "poll_vote", "scheduled_post", "feedback_update"} {
		if types[key] != false {
			t.Fatalf("default %s = %v, want false", key, types[key])
		}
	}
	// GET email status also includes resolved notify types.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email", nil, bobToken)
	if rec.Code != http.StatusOK || out["notify_types"].(map[string]any)["follow"] != true {
		t.Fatalf("email status notify types: %d %s", rec.Code, rec.Body.String())
	}

	// Validation.
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"bogus": true}}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("unknown type: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{}}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("empty types: %d %s", rec.Code, rec.Body.String())
	}

	// Partial update merges overrides.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"mention": false, "like": true}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update prefs: %d %s", rec.Code, rec.Body.String())
	}
	types = out["types"].(map[string]any)
	if types["mention"] != false || types["like"] != true || types["follow"] != true {
		t.Fatalf("updated types = %v", types)
	}

	// Preferences survive a snapshot round-trip.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	if rec, ok := loaded.GetAccountEmail(bobID); !ok || rec.NotifyTypes["mention"] != false || rec.NotifyTypes["like"] != true {
		t.Fatalf("reloaded email prefs = %+v ok=%v", rec, ok)
	}

	// Reset like to disabled for the negative test below.
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"like": false}}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("disable like email: %d %s", rec.Code, rec.Body.String())
	}

	// Follow notification sends an email by default.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + bobHandle}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body.String())
	}
	followMsg := smtpSrv.waitMessage(t, 3*time.Second)
	if followMsg.To != "bob@example.com" {
		t.Fatalf("follow email to = %s", followMsg.To)
	}
	headers, body := decodeMailBody(t, followMsg.Data)
	if !strings.Contains(headers["subject"], "新しいフォロワー") || !strings.Contains(body, "フォローされました") {
		t.Fatalf("follow email = headers=%v body=%q", headers, body)
	}

	// Like email is off by default: liking bob's post sends nothing to email.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "bob first post"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob post: %d %s", rec.Code, rec.Body.String())
	}
	firstPostID := out["post"].(map[string]any)["id"].(string)
	beforeCount := smtpSrv.messageCount()
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+firstPostID+"/like", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("like first post: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(300 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCount {
		t.Fatalf("like email sent while disabled: %d -> %d", beforeCount, after)
	}

	// Enable like email and like a second post.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"like": true}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable like email: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "bob second post"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob second post: %d %s", rec.Code, rec.Body.String())
	}
	secondPostID := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+secondPostID+"/like", nil, aliceToken); rec.Code != http.StatusOK {
		t.Fatalf("like second post: %d %s", rec.Code, rec.Body.String())
	}
	likeMsg := smtpSrv.waitMessage(t, 3*time.Second)
	likeHeaders, likeBody := decodeMailBody(t, likeMsg.Data)
	if !strings.Contains(likeHeaders["subject"], "いいねされました") || !strings.Contains(likeBody, "いいねしました") {
		t.Fatalf("like email = headers=%v body=%q", likeHeaders, likeBody)
	}

	// Reply email is enabled by default and does not leak the reply body text.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+secondPostID+"/reply", map[string]any{"content": "reply body secret"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
	}
	replyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	replyHeaders, replyBody := decodeMailBody(t, replyMsg.Data)
	if !strings.Contains(replyHeaders["subject"], "返信がありました") || !strings.Contains(replyBody, "返信しました") {
		t.Fatalf("reply email = headers=%v body=%q", replyHeaders, replyBody)
	}
	if strings.Contains(replyBody, "reply body secret") {
		t.Fatalf("reply email leaked post body: %q", replyBody)
	}

	// Login alert email can be disabled and re-enabled via preferences.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"login_alert": false}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable login alert email: %d %s", rec.Code, rec.Body.String())
	}
	beforeCount = smtpSrv.messageCount()
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusOK {
		t.Fatalf("login with alerts disabled: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(300 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCount {
		t.Fatalf("login alert email sent while disabled: %d -> %d", beforeCount, after)
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"types": map[string]any{"login_alert": true}}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable login alert email: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusOK {
		t.Fatalf("login with alerts enabled: %d %s", rec.Code, rec.Body.String())
	}
	loginMsg := smtpSrv.waitMessage(t, 3*time.Second)
	loginHeaders, _ := decodeMailBody(t, loginMsg.Data)
	if !strings.Contains(loginHeaders["subject"], "ログイン通知") {
		t.Fatalf("login alert subject = %q", loginHeaders["subject"])
	}
}
