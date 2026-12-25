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

func TestEmailQuietHours(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	srv, h, st, advance := newEmailTestEnv(t, smtpSrv.port())
	_, aliceToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, bobAcc := registerAccount(t, h, "bob")
	bobHandle := bobAcc["handle"].(string)

	// Verify bob's email address (consumes the verification mail).
	if rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("set email: %d %s", rec.Code, rec.Body.String())
	}
	verifyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	_, verifyBody := decodeMailBody(t, verifyMsg.Data)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": extractCode(t, verifyBody)}, bobToken); rec.Code != http.StatusOK {
		t.Fatalf("verify email: %d %s", rec.Code, rec.Body.String())
	}

	// Default quiet hours are disabled with a 22:00-07:00 placeholder.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/accounts/me/email/preferences", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("get prefs: %d %s", rec.Code, rec.Body.String())
	}
	quiet, ok := out["quiet_hours"].(map[string]any)
	if !ok || quiet["enabled"] != false || quiet["start"] != "22:00" || quiet["end"] != "07:00" || quiet["timezone_offset_minutes"] != float64(0) {
		t.Fatalf("default quiet hours = %v", out["quiet_hours"])
	}

	// Validation.
	badQuiet := []map[string]any{
		{"enabled": true, "start": "25:00", "end": "07:00", "timezone_offset_minutes": 540},
		{"enabled": true, "start": "22:00", "end": "7:00", "timezone_offset_minutes": 540},
		{"enabled": true, "start": "22:00", "end": "22:00", "timezone_offset_minutes": 540},
		{"enabled": true, "start": "22:00", "end": "07:00", "timezone_offset_minutes": 900},
		{"enabled": true, "start": "", "end": "07:00", "timezone_offset_minutes": 0},
	}
	for _, bad := range badQuiet {
		if rec, out := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{"quiet_hours": bad}, bobToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
			t.Fatalf("invalid quiet hours %v: %d %s", bad, rec.Code, rec.Body.String())
		}
	}

	// Clock starts at 2026-12-26 12:00 UTC = 21:00 JST (outside quiet hours).
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{
		"quiet_hours": map[string]any{"enabled": true, "start": "22:00", "end": "07:00", "timezone_offset_minutes": 540},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable quiet hours: %d %s", rec.Code, rec.Body.String())
	}
	quiet = out["quiet_hours"].(map[string]any)
	if quiet["enabled"] != true || quiet["start"] != "22:00" || quiet["end"] != "07:00" || quiet["timezone_offset_minutes"] != float64(540) {
		t.Fatalf("saved quiet hours = %v", quiet)
	}

	// Outside the window notifications are emailed immediately.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/follows", map[string]any{"target": "knotia:" + bobHandle}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("follow: %d %s", rec.Code, rec.Body.String())
	}
	followMsg := smtpSrv.waitMessage(t, 3*time.Second)
	followHeaders, followBody := decodeMailBody(t, followMsg.Data)
	if !strings.Contains(followHeaders["subject"], "新しいフォロワー") || !strings.Contains(followBody, "フォローされました") {
		t.Fatalf("immediate follow email = headers=%v body=%q", followHeaders, followBody)
	}

	// Enter quiet hours: 13:00 UTC = 22:00 JST.
	advance(time.Hour)
	beforeQuiet := smtpSrv.messageCount()
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "quiet post one"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob post: %d %s", rec.Code, rec.Body.String())
	}
	postOne := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postOne+"/reply", map[string]any{"content": "quiet reply secret"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("quiet reply: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(250 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeQuiet {
		t.Fatalf("quiet hours notification sent immediately: %d -> %d", beforeQuiet, after)
	}

	// Quiet hours and the delayed queue persist in the snapshot.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	if recLoaded, ok := loaded.GetAccountEmail(bobID); !ok || recLoaded.QuietHours == nil || !recLoaded.QuietHours.Enabled || recLoaded.QuietHours.TimezoneOffsetMinutes != 540 || len(recLoaded.DigestQueue) != 1 || recLoaded.DigestNotBefore == nil {
		t.Fatalf("reloaded quiet state = %+v ok=%v", recLoaded, ok)
	}

	// Still quiet at 06:59 JST (21:59 UTC): nothing is sent.
	advance(8*time.Hour + 59*time.Minute)
	srv.ProcessDueEmailDigests(context.Background())
	time.Sleep(150 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeQuiet {
		t.Fatalf("digest sent during quiet hours: %d -> %d", beforeQuiet, after)
	}

	// 07:01 JST (22:01 UTC): the queued notification is delivered once.
	advance(2 * time.Minute)
	srv.ProcessDueEmailDigests(context.Background())
	quietMsg := smtpSrv.waitMessage(t, 3*time.Second)
	quietHeaders, quietBody := decodeMailBody(t, quietMsg.Data)
	if !strings.Contains(quietHeaders["subject"], "通知まとめ（1件）") || !strings.Contains(quietBody, "返信しました") {
		t.Fatalf("post-quiet digest = headers=%v body=%q", quietHeaders, quietBody)
	}
	if strings.Contains(quietBody, "quiet reply secret") {
		t.Fatalf("post-quiet digest leaked content: %q", quietBody)
	}
	if recAfter, _ := st.GetAccountEmail(bobID); len(recAfter.DigestQueue) != 0 || recAfter.DigestNotBefore != nil {
		t.Fatalf("quiet queue not cleared: %+v", recAfter)
	}

	// Move back into quiet hours (22:01 JST) and confirm login alerts bypass it.
	advance(15 * time.Hour)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusOK {
		t.Fatalf("login bob: %d %s", rec.Code, rec.Body.String())
	}
	loginMsg := smtpSrv.waitMessage(t, 3*time.Second)
	loginHeaders, _ := decodeMailBody(t, loginMsg.Data)
	if !strings.Contains(loginHeaders["subject"], "ログイン通知") {
		t.Fatalf("quiet-hours login alert subject = %q", loginHeaders["subject"])
	}

	// Disabling quiet hours releases queued notifications on the next run.
	beforeFlush := smtpSrv.messageCount()
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "quiet post two"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second bob post: %d %s", rec.Code, rec.Body.String())
	}
	postTwo := out["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postTwo+"/reply", map[string]any{"content": "flush reply secret"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("flush reply: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(200 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeFlush {
		t.Fatalf("quiet reply sent before disabling quiet hours: %d -> %d", beforeFlush, after)
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{
		"quiet_hours": map[string]any{"enabled": false, "start": "22:00", "end": "07:00", "timezone_offset_minutes": 540},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable quiet hours: %d %s", rec.Code, rec.Body.String())
	}
	srv.ProcessDueEmailDigests(context.Background())
	flushMsg := smtpSrv.waitMessage(t, 3*time.Second)
	flushHeaders, flushBody := decodeMailBody(t, flushMsg.Data)
	if !strings.Contains(flushHeaders["subject"], "通知まとめ（1件）") || !strings.Contains(flushBody, "返信しました") {
		t.Fatalf("quiet-disable flush = headers=%v body=%q", flushHeaders, flushBody)
	}
	if strings.Contains(flushBody, "flush reply secret") {
		t.Fatalf("flush digest leaked content: %q", flushBody)
	}

	// Hourly digest and quiet hours combine: delivery waits for both the
	// one-hour window and the quiet-hours end.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email/preferences", map[string]any{
		"frequency":   "hourly",
		"quiet_hours": map[string]any{"enabled": true, "start": "22:00", "end": "07:00", "timezone_offset_minutes": 0},
	}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set hourly + UTC quiet hours: %d %s", rec.Code, rec.Body.String())
	}
	var createOut map[string]any
	// Current clock is 13:01 UTC; advance to 22:01 UTC (quiet start, UTC offset 0).
	advance(9 * time.Hour)
	beforeCombo := smtpSrv.messageCount()
	rec, createOut = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "combo post"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("combo bob post: %d %s", rec.Code, rec.Body.String())
	}
	comboPost := createOut["post"].(map[string]any)["id"].(string)
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/posts/"+comboPost+"/reply", map[string]any{"content": "combo reply"}, aliceToken); rec.Code != http.StatusCreated {
		t.Fatalf("combo reply: %d %s", rec.Code, rec.Body.String())
	}
	// One hour later the digest window elapsed, but quiet hours still block it.
	advance(time.Hour + 5*time.Minute)
	srv.ProcessDueEmailDigests(context.Background())
	time.Sleep(150 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCombo {
		t.Fatalf("hourly digest sent during quiet hours: %d -> %d", beforeCombo, after)
	}
	// 07:06 UTC: quiet hours ended, digest is delivered.
	advance(8 * time.Hour)
	srv.ProcessDueEmailDigests(context.Background())
	comboMsg := smtpSrv.waitMessage(t, 3*time.Second)
	comboHeaders, comboBody := decodeMailBody(t, comboMsg.Data)
	if !strings.Contains(comboHeaders["subject"], "通知まとめ（1件）") || !strings.Contains(comboBody, "返信しました") {
		t.Fatalf("combined quiet+hourly digest = headers=%v body=%q", comboHeaders, comboBody)
	}
	if strings.Contains(comboBody, "combo reply") {
		t.Fatalf("combined digest leaked content: %q", comboBody)
	}
}
