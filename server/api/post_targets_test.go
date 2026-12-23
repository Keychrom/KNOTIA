package api_test

import (
	"net/http"
	"testing"
)

func TestCreatePostTargetsValidation(t *testing.T) {
	h, _ := newTestHandler(t)
	_, token, _ := registerAccount(t, h, "targetsuser")

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "concrnt only", "visibility": "public", "targets": []string{"concrnt", "matrix"},
	}, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with targets status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["post"] == nil {
		t.Fatalf("missing post in %s", rec.Body.String())
	}

	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{
		"content": "bad target", "visibility": "public", "targets": []string{"bogus"},
	}, token)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown target status=%d, want 400 (%s)", rec.Code, rec.Body.String())
	}
}
