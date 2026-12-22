package atproto_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knotia-project/knotia/adapters/atproto"
)

func TestSetBaseURLsFallback(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusInternalServerError)
	}))
	defer failing.Close()
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/app.bsky.actor.getProfile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"did": "did:plc:alice", "handle": r.URL.Query().Get("actor"), "displayName": "Alice",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer healthy.Close()

	a := atproto.NewWithOptions(nil, failing.URL)
	a.SetBaseURLs([]string{failing.URL + "/", healthy.URL + "/", healthy.URL})
	if got := a.BaseURLs(); len(got) != 2 || got[0] != failing.URL || got[1] != healthy.URL {
		t.Fatalf("BaseURLs = %v", got)
	}
	profile, err := a.FetchProfile(context.Background(), "alice.bsky.social")
	if err != nil {
		t.Fatalf("FetchProfile with fallback: %v", err)
	}
	if profile.DisplayName != "Alice" || profile.ID != "did:plc:alice" {
		t.Errorf("profile = %+v", profile)
	}
	// Empty list resets to the default public AppView.
	a.SetBaseURLs(nil)
	if got := a.BaseURLs(); len(got) != 1 || got[0] != "https://public.api.bsky.app" {
		t.Errorf("default BaseURLs = %v", got)
	}
}
