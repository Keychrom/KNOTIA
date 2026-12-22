package api_test

import (
	"net/http"
	"testing"
)

func TestLoginRateLimit(t *testing.T) {
	h, _ := newTestHandler(t)
	registerAccount(t, h, "alice")

	for i := 0; i < 5; i++ {
		rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": "alice", "password": "wrong-password",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status=%d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": "wrong-password",
	})
	if rec.Code != http.StatusTooManyRequests || errorCode(t, out) != "rate_limited" {
		t.Fatalf("6th attempt: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Errorf("missing Retry-After header")
	}
	// Even the correct password is blocked while the limiter is active.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
		"username": "alice", "password": testPassword,
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("correct password while limited: status=%d, want 429", rec.Code)
	}
}
