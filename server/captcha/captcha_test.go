package captcha

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func siteverifyServer(t *testing.T, wantSecret string, response string, status int, check func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if check != nil {
			check(r)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := r.Form.Get("secret"); got != wantSecret {
			t.Errorf("secret = %q, want %q", got, wantSecret)
		}
		if got := r.Form.Get("response"); got == "" {
			t.Errorf("response token missing")
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("content-type = %q", ct)
		}
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(response))
	}))
}

func TestRecaptchaV2(t *testing.T) {
	okSrv := siteverifyServer(t, "secret", `{"success":true,"hostname":"example.com"}`, 0, func(r *http.Request) {
		if r.FormValue("remoteip") != "203.0.113.5" {
			t.Errorf("remoteip not forwarded")
		}
	})
	defer okSrv.Close()
	svc := NewWithEndpoints(okSrv.URL, okSrv.URL)
	req := VerificationRequest{Provider: "recaptcha", Mode: "v2", Secret: "secret", Token: "tok", RemoteIP: "203.0.113.5"}
	if err := svc.Verify(context.Background(), req); err != nil {
		t.Fatalf("v2 success: %v", err)
	}
	if err := svc.Verify(context.Background(), req); err != nil {
		t.Fatalf("unused")
	}
	// Missing token fails before any HTTP call.
	req.Token = ""
	if err := svc.Verify(context.Background(), req); !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("empty token err = %v", err)
	}

	failSrv := siteverifyServer(t, "secret", `{"success":false,"error-codes":["invalid-input-response"]}`, 0, nil)
	defer failSrv.Close()
	failSvc := NewWithEndpoints(failSrv.URL, failSrv.URL)
	if err := failSvc.Verify(context.Background(), VerificationRequest{Provider: "recaptcha", Mode: "v2", Secret: "secret", Token: "bad"}); !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("v2 fail err = %v", err)
	}
}

func TestRecaptchaV3ScoreAndAction(t *testing.T) {
	srv := siteverifyServer(t, "secret", `{"success":true,"score":0.9,"action":"login"}`, 0, nil)
	defer srv.Close()
	svc := NewWithEndpoints(srv.URL, srv.URL)
	base := VerificationRequest{Provider: "recaptcha", Mode: "v3", Secret: "secret", Token: "tok", ExpectedAction: "login", MinScore: 0.5}
	if err := svc.Verify(context.Background(), base); err != nil {
		t.Fatalf("v3 success: %v", err)
	}
	// Wrong action.
	wrongAction := base
	wrongAction.ExpectedAction = "register"
	if err := svc.Verify(context.Background(), wrongAction); !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("v3 action mismatch err = %v", err)
	}
	// Score below threshold.
	lowScoreSrv := siteverifyServer(t, "secret", `{"success":true,"score":0.2,"action":"login"}`, 0, nil)
	defer lowScoreSrv.Close()
	lowSvc := NewWithEndpoints(lowScoreSrv.URL, lowScoreSrv.URL)
	lowReq := base
	lowReq.MinScore = 0.5
	if err := lowSvc.Verify(context.Background(), lowReq); !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("v3 low score err = %v", err)
	}
	// Unsupported mode is an error, not a verification failure.
	badMode := base
	badMode.Mode = "v4"
	if err := svc.Verify(context.Background(), badMode); err == nil || errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("v3 bad mode err = %v", err)
	}
}

func TestTurnstileAndErrors(t *testing.T) {
	var gotToken, gotSecret, gotIP string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotToken = r.Form.Get("response")
		gotSecret = r.Form.Get("secret")
		gotIP = r.Form.Get("remoteip")
		_, _ = w.Write([]byte(`{"success":true,"hostname":"example.com"}`))
	}))
	defer srv.Close()
	svc := NewWithEndpoints(srv.URL, srv.URL)
	if err := svc.Verify(context.Background(), VerificationRequest{
		Provider: "turnstile", Secret: "ts-secret", Token: "ts-token", RemoteIP: "198.51.100.7",
	}); err != nil {
		t.Fatalf("turnstile success: %v", err)
	}
	if gotToken != "ts-token" || gotSecret != "ts-secret" || gotIP != "198.51.100.7" {
		t.Fatalf("turnstile form = %q / %q / %q", gotToken, gotSecret, gotIP)
	}
	failSrv := siteverifyServer(t, "secret", `{"success":false}`, 0, nil)
	defer failSrv.Close()
	if err := NewWithEndpoints(failSrv.URL, failSrv.URL).Verify(context.Background(), VerificationRequest{Provider: "turnstile", Secret: "secret", Token: "bad"}); !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("turnstile fail err = %v", err)
	}
	// HTTP 500 is a transport error, not ErrVerificationFailed.
	errSrv := siteverifyServer(t, "secret", `{}`, http.StatusInternalServerError, nil)
	defer errSrv.Close()
	err := NewWithEndpoints(errSrv.URL, errSrv.URL).Verify(context.Background(), VerificationRequest{Provider: "turnstile", Secret: "secret", Token: "tok"})
	if err == nil || errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("turnstile http 500 err = %v", err)
	}
	// Invalid JSON is a transport/parse error.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not-json")) }))
	defer badSrv.Close()
	err = NewWithEndpoints(badSrv.URL, badSrv.URL).Verify(context.Background(), VerificationRequest{Provider: "turnstile", Secret: "secret", Token: "tok"})
	if err == nil || errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("turnstile bad json err = %v", err)
	}
	// Unknown provider.
	if err := svc.Verify(context.Background(), VerificationRequest{Provider: "unknown", Secret: "s", Token: "t"}); err == nil || errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("unknown provider err = %v", err)
	}
}
