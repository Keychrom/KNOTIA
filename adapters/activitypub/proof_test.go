package activitypub_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/server/model"
)

func TestVerifyOwnership(t *testing.T) {
	const challenge = "knotia-verify-1234567890"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/activity+json")
		_, _ = w.Write([]byte(`{
			"id": "` + srv.URL + `/users/alice",
			"type": "Person",
			"preferredUsername": "alice",
			"name": "Alice",
			"summary": "<p>Hello! KNOTIA proof: ` + challenge + `</p>"
		}`))
	}))
	defer srv.Close()

	a := activitypub.NewWithClient(srv.Client())
	actorURL := srv.URL + "/users/alice"

	if err := a.VerifyOwnership(context.Background(), actorURL, model.Proof{Method: "http-get", Challenge: challenge}); err != nil {
		t.Fatalf("VerifyOwnership valid: %v", err)
	}
	if err := a.VerifyOwnership(context.Background(), actorURL, model.Proof{Method: "http-get", Challenge: "knotia-verify-wrong-000000"}); err == nil {
		t.Errorf("wrong challenge should fail")
	}
	if err := a.VerifyOwnership(context.Background(), actorURL, model.Proof{Method: "http-get", Challenge: "short"}); err == nil {
		t.Errorf("short challenge should fail")
	}
	if err := a.VerifyOwnership(context.Background(), actorURL, model.Proof{Method: "nostr-signature", Challenge: challenge}); err == nil {
		t.Errorf("unsupported proof method should fail")
	}
}
