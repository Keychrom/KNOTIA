package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	captchapkg "github.com/knotia-project/knotia/server/captcha"
	"github.com/knotia-project/knotia/server/settings"
)

type fakeCaptchaVerifier struct {
	mu       sync.Mutex
	requests []captchapkg.VerificationRequest
	err      error
}

func (f *fakeCaptchaVerifier) Verify(ctx context.Context, req captchapkg.VerificationRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	return f.err
}

func (f *fakeCaptchaVerifier) last() captchapkg.VerificationRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return captchapkg.VerificationRequest{}
	}
	return f.requests[len(f.requests)-1]
}

func (f *fakeCaptchaVerifier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeCaptchaVerifier) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func setupCaptchaTest(t *testing.T, overrides map[string]string) (http.Handler, *fakeCaptchaVerifier) {
	t.Helper()
	h, _, srv := newTestServer(t)
	cfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{
		"registration_policy":    "open",
		"edit_window":            "",
		"cors_origin":            "*",
		"captcha_provider":       "none",
		"captcha_recaptcha_mode": "v2",
		"captcha_site_key":       "",
		"captcha_secret_key":     "",
		"captcha_min_score":      "0.5",
	}
	for k, v := range overrides {
		defaults[k] = v
	}
	srv.SetSettings(cfg, defaults, nil)
	fake := &fakeCaptchaVerifier{}
	srv.SetCaptchaVerifier(fake)
	return h, fake
}

func TestCaptchaLoginAndRegistration(t *testing.T) {
	h, fake := setupCaptchaTest(t, map[string]string{
		"captcha_provider":       "recaptcha",
		"captcha_recaptcha_mode": "v3",
		"captcha_site_key":       "site-key",
		"captcha_secret_key":     "secret-key",
		"captcha_min_score":      "0.7",
	})

	// Public config reveals the site key but never the secret.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/captcha", nil)
	if rec.Code != http.StatusOK || out["enabled"] != true || out["provider"] != "recaptcha" ||
		out["site_key"] != "site-key" || out["recaptcha_mode"] != "v3" {
		t.Fatalf("captcha config: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-key") {
		t.Fatalf("captcha config leaked secret: %s", rec.Body.String())
	}

	// Registration requires a captcha token, then passes it to the verifier.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{"username": "alice", "password": testPassword})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "captcha_required" {
		t.Fatalf("register without captcha: %d %s", rec.Code, rec.Body.String())
	}
	if fake.count() != 0 {
		t.Fatalf("verifier called without token: %d", fake.count())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "alice", "password": testPassword, "captcha_token": "reg-token",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register with captcha: %d %s", rec.Code, rec.Body.String())
	}
	req := fake.last()
	if req.Provider != "recaptcha" || req.Mode != "v3" || req.Secret != "secret-key" || req.Token != "reg-token" ||
		req.ExpectedAction != "register" || req.MinScore != 0.7 || req.RemoteIP == "" {
		t.Fatalf("register verifier request = %+v", req)
	}
	aliceToken := out["token"].(string)
	_ = aliceToken

	// Second account for login tests.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "bob", "password": testPassword, "captcha_token": "reg2-token",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register bob: %d %s", rec.Code, rec.Body.String())
	}

	// Login requires a captcha token and verifies it with action=login.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "captcha_required" {
		t.Fatalf("login without captcha: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword, "captcha_token": "login-token",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login with captcha: %d %s", rec.Code, rec.Body.String())
	}
	req = fake.last()
	if req.Token != "login-token" || req.ExpectedAction != "login" || req.Secret != "secret-key" {
		t.Fatalf("login verifier request = %+v", req)
	}

	// Provider rejection -> 403 captcha_failed.
	fake.setErr(captchapkg.ErrVerificationFailed)
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword, "captcha_token": "bad-token",
	}); rec.Code != http.StatusForbidden || errorCode(t, out) != "captcha_failed" {
		t.Fatalf("captcha rejected login: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "carol", "password": testPassword, "captcha_token": "bad-token",
	}); rec.Code != http.StatusForbidden || errorCode(t, out) != "captcha_failed" {
		t.Fatalf("captcha rejected register: %d %s", rec.Code, rec.Body.String())
	}

	// Transport/provider outage -> 503 captcha_unavailable (fail closed).
	fake.setErr(errors.New("siteverify unreachable"))
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "bob", "password": testPassword, "captcha_token": "any-token",
	}); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "captcha_unavailable" {
		t.Fatalf("captcha unavailable login: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCaptchaNotConfigured(t *testing.T) {
	h, fake := setupCaptchaTest(t, map[string]string{
		"captcha_provider":   "turnstile",
		"captcha_site_key":   "only-site-key",
		"captcha_secret_key": "",
	})
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/captcha", nil)
	if rec.Code != http.StatusOK || out["enabled"] != true || out["provider"] != "turnstile" || out["site_key"] != "only-site-key" {
		t.Fatalf("incomplete captcha config: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts", map[string]any{
		"username": "alice", "password": testPassword, "captcha_token": "tok",
	}); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "captcha_not_configured" {
		t.Fatalf("register incomplete config: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword, "captcha_token": "tok",
	}); rec.Code != http.StatusServiceUnavailable || errorCode(t, out) != "captcha_not_configured" {
		t.Fatalf("login incomplete config: %d %s", rec.Code, rec.Body.String())
	}
	if fake.count() != 0 {
		t.Fatalf("verifier called for incomplete config: %d", fake.count())
	}
}

func TestCaptchaSettingsAdmin(t *testing.T) {
	h, _ := setupCaptchaTest(t, nil)
	_, adminToken, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings: %d %s", rec.Code, rec.Body.String())
	}
	foundGroup := false
	for _, raw := range out["groups"].([]any) {
		group := raw.(map[string]any)
		if group["name"] == "CAPTCHA・ボット対策" {
			foundGroup = true
			if items := group["items"].([]any); len(items) != 5 {
				t.Fatalf("captcha group items = %d", len(items))
			}
		}
	}
	if !foundGroup {
		t.Fatalf("CAPTCHA・ボット対策 settings group missing")
	}

	// Enabling a provider without keys is rejected.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"captcha_provider": "recaptcha"},
	}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("provider without keys: %d %s", rec.Code, rec.Body.String())
	}
	// Unknown provider/score rejected by select validation.
	if rec, out := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"captcha_provider": "hcaptcha"},
	}, adminToken); rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_input" {
		t.Fatalf("unknown provider: %d %s", rec.Code, rec.Body.String())
	}
	// Full reCAPTCHA v3 configuration saves.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{
			"captcha_provider":       "recaptcha",
			"captcha_recaptcha_mode": "v3",
			"captcha_site_key":       "site-123",
			"captcha_secret_key":     "secret-456",
			"captcha_min_score":      "0.7",
		},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("save captcha settings: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/captcha", nil)
	if rec.Code != http.StatusOK || out["enabled"] != true || out["provider"] != "recaptcha" ||
		out["site_key"] != "site-123" || out["recaptcha_mode"] != "v3" {
		t.Fatalf("public captcha config: %d %s", rec.Code, rec.Body.String())
	}
	// Switching to Turnstile keeps the keys and updates the public config.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"captcha_provider": "turnstile"},
	}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("switch to turnstile: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/captcha", nil)
	if rec.Code != http.StatusOK || out["enabled"] != true || out["provider"] != "turnstile" {
		t.Fatalf("turnstile public config: %d %s", rec.Code, rec.Body.String())
	}
	// Disabling hides provider/site key.
	if rec, _ := doJSON(t, h, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"values": map[string]any{"captcha_provider": "none"},
	}, adminToken); rec.Code != http.StatusOK {
		t.Fatalf("disable captcha: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/auth/captcha", nil)
	if rec.Code != http.StatusOK || out["enabled"] != false || out["provider"] != "" || out["site_key"] != "" {
		t.Fatalf("disabled public config: %d %s", rec.Code, rec.Body.String())
	}
}
