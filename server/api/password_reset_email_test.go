package api_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

func (s *fakeSMTPServer) messageCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}

func TestPasswordResetByEmail(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	h, _, _ := newEmailTestServer(t, smtpSrv.port())
	_, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	// Verify bob's email address first.
	rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/accounts/me/email", map[string]any{"email": "bob@example.com"}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set email: %d %s", rec.Code, rec.Body.String())
	}
	verifyMsg := smtpSrv.waitMessage(t, 3*time.Second)
	_, verifyBody := decodeMailBody(t, verifyMsg.Data)
	verifyCode := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(verifyBody)
	if len(verifyCode) < 2 {
		t.Fatalf("verification code missing: %q", verifyBody)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/email/verify", map[string]any{"code": verifyCode[1]}, bobToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify email: %d %s", rec.Code, rec.Body.String())
	}

	// Invalid email format is rejected.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/email", map[string]any{"email": "not-an-email"}); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("invalid email: %d %s", rec.Code, rec.Body.String())
	}

	// Unknown (but valid) email gets the same generic response and sends nothing.
	beforeCount := smtpSrv.messageCount()
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/email", map[string]any{"email": "nobody@example.com"})
	if rec.Code != http.StatusOK || out["status"] != "ok" || !strings.Contains(out["message"].(string), "送信しました") {
		t.Fatalf("unknown email: %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(150 * time.Millisecond)
	if after := smtpSrv.messageCount(); after != beforeCount {
		t.Fatalf("unknown email sent mail: %d -> %d", beforeCount, after)
	}

	// Known verified email receives a reset code.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/email", map[string]any{"email": "Bob@Example.COM"})
	if rec.Code != http.StatusOK || out["status"] != "ok" {
		t.Fatalf("reset email request: %d %s", rec.Code, rec.Body.String())
	}
	resetMsg := smtpSrv.waitMessage(t, 3*time.Second)
	if resetMsg.To != "bob@example.com" || resetMsg.From != "no-reply@example.test" {
		t.Fatalf("reset mail envelope = %s -> %s", resetMsg.From, resetMsg.To)
	}
	headers, body := decodeMailBody(t, resetMsg.Data)
	if !strings.Contains(headers["subject"], "パスワード再設定") {
		t.Fatalf("reset mail subject = %q", headers["subject"])
	}
	if !strings.Contains(body, "ユーザー名: bob") || !strings.Contains(body, "再設定コード: kpr_") {
		t.Fatalf("reset mail body = %q", body)
	}
	codeMatch := regexp.MustCompile(`kpr_[A-Za-z0-9_-]+`).FindString(body)
	if codeMatch == "" {
		t.Fatalf("reset code missing from body: %q", body)
	}

	// The mailed code works with the existing password reset endpoint.
	newPassword := "new-password-12345"
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"username": "bob", "code": codeMatch, "new_password": newPassword,
	})
	if rec.Code != http.StatusOK || out["status"] != "ok" {
		t.Fatalf("consume reset code: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, bobToken); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session after reset: %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old password login: %d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": newPassword}); rec.Code != http.StatusOK {
		t.Fatalf("new password login: %d %s", rec.Code, rec.Body.String())
	}
	// A reset code can only be used once.
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset", map[string]any{
		"username": "bob", "code": codeMatch, "new_password": "another-password-123",
	}); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_reset_code" {
		t.Fatalf("reused reset code: %d %s", rec.Code, rec.Body.String())
	}
	_ = aliceToken
}

func TestPasswordResetEmailRateLimit(t *testing.T) {
	smtpSrv := startFakeSMTP(t)
	h, _, _ := newEmailTestServer(t, smtpSrv.port())
	_, _, _ = registerAccount(t, h, "alice")

	for i := 0; i < 5; i++ {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/email", map[string]any{"email": "nobody@example.com"})
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/password-reset/email", map[string]any{"email": "nobody@example.com"})
	if rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limited request: %d %s", rec.Code, rec.Body.String())
	}
}
