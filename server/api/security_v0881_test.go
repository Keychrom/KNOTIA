package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/webhooks"
)

func TestSecurityWebhooks(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminID, adminToken, _ := registerAccount(t, h, "alice")
	bobID, bobToken, _ := registerAccount(t, h, "bob")

	type capturedEvent struct {
		event string
		body  []byte
	}
	var mu sync.Mutex
	var captured []capturedEvent
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		captured = append(captured, capturedEvent{event: r.Header.Get("X-Knotia-Event"), body: body})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer receiver.Close()

	// The event catalog advertises the new security events.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks", nil, adminToken)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"session.created"`) ||
		!strings.Contains(rec.Body.String(), `"two_factor.reset"`) {
		t.Fatalf("security events missing from catalog: %d %s", rec.Code, rec.Body.String())
	}

	// Subscribe to every event explicitly (the catalog must fit in the limit).
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{
		"name": "Security Hook", "url": receiver.URL, "secret": "security-webhook-secret",
		"events": model.WebhookEventTypes, "enabled": true,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create security webhook: %d %s", rec.Code, rec.Body.String())
	}

	// 1. Password login emits session.created.
	rec, out = doJSONHeaders(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword,
	}, map[string]string{
		"User-Agent":      "HookBrowser/1.0",
		"X-Forwarded-For": "203.0.113.55",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login bob: %d %s", rec.Code, rec.Body.String())
	}
	bobLoginToken := out["token"].(string)

	// 2. Token create / update / rotate / revoke.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{
		"name": "hook-token", "scopes": []string{"read"}, "allowed_ips": []string{"203.0.113.0/24"},
	}, bobLoginToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	token1 := out["token"].(string)
	token1ID := out["token_info"].(map[string]any)["id"].(string)

	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/auth/tokens/"+token1ID, map[string]any{
		"name": "hook-renamed", "scopes": []string{"read", "write"}, "expires_in_days": 30,
	}, bobLoginToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("update token: %d %s", rec.Code, rec.Body.String())
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens/"+token1ID+"/rotate", nil, bobLoginToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rotate token: %d %s", rec.Code, rec.Body.String())
	}
	token2 := out["token"].(string)
	token2ID := out["token_info"].(map[string]any)["id"].(string)

	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/tokens/"+token2ID, nil, bobLoginToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke token: %d %s", rec.Code, rec.Body.String())
	}

	// 3. 2FA enable / recovery-code regeneration / disable.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/setup", nil, bobLoginToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa setup: %d %s", rec.Code, rec.Body.String())
	}
	secret := out["secret"].(string)
	code, _ := auth.GenerateTOTPCode(secret, totpTestNow)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/confirm", map[string]any{"code": code}, bobLoginToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa confirm: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/recovery-codes", map[string]any{
		"password": testPassword, "code": code,
	}, bobLoginToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa recovery regen: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/2fa/totp/disable", map[string]any{
		"password": testPassword, "code": code,
	}, bobLoginToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("2fa disable: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Administrator TOTP reset.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/users/"+bobID+"/2fa/reset", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin 2fa reset: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Session revocation (Bob's registration session revoked from the login session).
	registrationSessionID := ""
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("sessions: %d %s", rec.Code, rec.Body.String())
	}
	for _, item := range out["sessions"].([]any) {
		s := item.(map[string]any)
		if s["current"] == true {
			registrationSessionID = s["id"].(string)
		}
	}
	if registrationSessionID == "" {
		t.Fatalf("registration session not found")
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/auth/sessions/"+registrationSessionID, nil, bobLoginToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke session: %d %s", rec.Code, rec.Body.String())
	}

	expected := map[string]int{
		"session.created":                 1,
		"session.revoked":                 1,
		"token.created":                   1,
		"token.updated":                   1,
		"token.rotated":                   1,
		"token.revoked":                   1,
		"two_factor.enabled":              1,
		"two_factor.recovery_regenerated": 1,
		"two_factor.disabled":             1,
		"two_factor.reset":                1,
	}
	if !waitForCondition(5*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		counts := map[string]int{}
		for _, c := range captured {
			counts[c.event]++
		}
		for event, want := range expected {
			if counts[event] < want {
				return false
			}
		}
		return true
	}) {
		mu.Lock()
		events := make([]string, 0, len(captured))
		for _, c := range captured {
			events = append(events, c.event)
		}
		mu.Unlock()
		t.Fatalf("security webhook events not delivered: %v", events)
	}

	mu.Lock()
	defer mu.Unlock()
	envelopes := map[string]webhooks.Envelope{}
	raw := map[string]string{}
	for _, c := range captured {
		var env webhooks.Envelope
		if err := json.Unmarshal(c.body, &env); err != nil {
			t.Fatalf("decode webhook %s: %v", c.event, err)
		}
		// Keep the first occurrence of each event for field assertions.
		if _, ok := envelopes[c.event]; !ok {
			envelopes[c.event] = env
			raw[c.event] = string(c.body)
		}
	}

	// Session events.
	sessEnv := envelopes["session.created"]
	if sessEnv.Data["account_id"] != bobID || sessEnv.Data["method"] != "password" ||
		sessEnv.Data["ip"] != "203.0.113.55" || sessEnv.Data["user_agent"] != "HookBrowser/1.0" ||
		sessEnv.Data["new_device"] != true || sessEnv.Data["session_id"] == "" {
		t.Fatalf("session.created data = %v", sessEnv.Data)
	}
	if strings.Contains(raw["session.created"], bobLoginToken) {
		t.Fatalf("session.created leaked plaintext session token")
	}
	revokedEnv := envelopes["session.revoked"]
	if revokedEnv.Data["account_id"] != bobID || revokedEnv.Data["session_id"] != registrationSessionID || revokedEnv.Data["by_admin"] != false {
		t.Fatalf("session.revoked data = %v", revokedEnv.Data)
	}

	// Token events never include plaintext tokens.
	createdEnv := envelopes["token.created"]
	if createdEnv.Data["token_id"] != token1ID || createdEnv.Data["name"] != "hook-token" ||
		createdEnv.Data["prefix"] == "" {
		t.Fatalf("token.created data = %v", createdEnv.Data)
	}
	if strings.Contains(raw["token.created"], token1) {
		t.Fatalf("token.created leaked plaintext token")
	}
	if scopes, _ := createdEnv.Data["scopes"].([]any); len(scopes) != 1 || scopes[0] != "read" {
		t.Fatalf("token.created scopes = %v", createdEnv.Data["scopes"])
	}
	if ips, _ := createdEnv.Data["allowed_ips"].([]any); len(ips) != 1 || ips[0] != "203.0.113.0/24" {
		t.Fatalf("token.created allowed_ips = %v", createdEnv.Data["allowed_ips"])
	}
	updatedEnv := envelopes["token.updated"]
	if updatedEnv.Data["token_id"] != token1ID || updatedEnv.Data["name"] != "hook-renamed" || updatedEnv.Data["expires_at"] == nil {
		t.Fatalf("token.updated data = %v", updatedEnv.Data)
	}
	if scopes, _ := updatedEnv.Data["scopes"].([]any); len(scopes) != 2 || scopes[1] != "write" {
		t.Fatalf("token.updated scopes = %v", updatedEnv.Data["scopes"])
	}
	rotatedEnv := envelopes["token.rotated"]
	if rotatedEnv.Data["token_id"] != token2ID || rotatedEnv.Data["previous_token_id"] != token1ID || rotatedEnv.Data["name"] != "hook-renamed" {
		t.Fatalf("token.rotated data = %v", rotatedEnv.Data)
	}
	if strings.Contains(raw["token.rotated"], token2) {
		t.Fatalf("token.rotated leaked plaintext token")
	}
	revokedTokEnv := envelopes["token.revoked"]
	if revokedTokEnv.Data["token_id"] != token2ID || revokedTokEnv.Data["name"] != "hook-renamed" || revokedTokEnv.Data["by_admin"] != false {
		t.Fatalf("token.revoked data = %v", revokedTokEnv.Data)
	}

	// 2FA events.
	if envelopes["two_factor.enabled"].Data["account_id"] != bobID || envelopes["two_factor.enabled"].Data["username"] != "bob" {
		t.Fatalf("two_factor.enabled data = %v", envelopes["two_factor.enabled"].Data)
	}
	if envelopes["two_factor.recovery_regenerated"].Data["account_id"] != bobID {
		t.Fatalf("two_factor.recovery_regenerated data = %v", envelopes["two_factor.recovery_regenerated"].Data)
	}
	if envelopes["two_factor.disabled"].Data["account_id"] != bobID || envelopes["two_factor.disabled"].Data["used_recovery_code"] != false {
		t.Fatalf("two_factor.disabled data = %v", envelopes["two_factor.disabled"].Data)
	}
	resetEnv := envelopes["two_factor.reset"]
	if resetEnv.Data["account_id"] != bobID || resetEnv.Data["by_admin"] != true ||
		resetEnv.Data["actor_id"] != adminID || resetEnv.Data["was_enabled"] != false {
		t.Fatalf("two_factor.reset data = %v", resetEnv.Data)
	}
}
