package atproto_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func TestFetchProfileAndPost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/app.bsky.actor.getProfile":
			if r.URL.Query().Get("actor") != "suiren.bsky.social" {
				t.Errorf("actor = %q", r.URL.Query().Get("actor"))
			}
			_, _ = w.Write([]byte(`{
				"did": "did:plc:suiren",
				"handle": "suiren.bsky.social",
				"displayName": "Suiren",
				"description": "Hello Bluesky",
				"avatar": "https://cdn.example/avatar.jpg"
			}`))
		case "/xrpc/app.bsky.feed.getPosts":
			if r.URL.Query().Get("uris") != "at://did:plc:suiren/app.bsky.feed.post/abc" {
				t.Errorf("uris = %q", r.URL.Query().Get("uris"))
			}
			_, _ = w.Write([]byte(`{
				"posts": [{
					"uri": "at://did:plc:suiren/app.bsky.feed.post/abc",
					"cid": "bafyreiexample",
					"author": {"did": "did:plc:suiren", "handle": "suiren.bsky.social", "displayName": "Suiren"},
					"record": {
						"$type": "app.bsky.feed.post",
						"text": "Hello from Bluesky",
						"createdAt": "2026-12-22T09:30:00.000Z",
						"reply": {"parent": {"uri": "at://did:plc:other/app.bsky.feed.post/root"}}
					}
				}]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := atproto.NewWithOptions(srv.Client(), srv.URL)

	profile, err := a.FetchProfile(context.Background(), "suiren.bsky.social")
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.ID != "did:plc:suiren" || profile.Handle != "suiren.bsky.social" || profile.DisplayName != "Suiren" {
		t.Errorf("profile = %+v", profile)
	}

	post, err := a.FetchPost(context.Background(), "at://did:plc:suiren/app.bsky.feed.post/abc")
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Content != "Hello from Bluesky" {
		t.Errorf("content = %q", post.Content)
	}
	if post.InReplyTo != "at://did:plc:other/app.bsky.feed.post/root" {
		t.Errorf("in_reply_to = %q", post.InReplyTo)
	}
	if post.SignatureReference != "bafyreiexample" {
		t.Errorf("signature ref = %q", post.SignatureReference)
	}
	if post.Author.ID != "did:plc:suiren" {
		t.Errorf("author = %+v", post.Author)
	}
	if post.Visibility != model.VisibilityPublic {
		t.Errorf("visibility = %q", post.Visibility)
	}
}

func TestCapabilities(t *testing.T) {
	a := atproto.New()
	caps, err := a.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if caps.Level("emoji_reaction") != "unsupported" {
		t.Errorf("emoji_reaction = %q, want unsupported", caps.Level("emoji_reaction"))
	}
	if len(caps.Visibilities) != 1 || caps.Visibilities[0] != model.VisibilityPublic {
		t.Errorf("visibilities = %v, want [public]", caps.Visibilities)
	}
	if _, err := a.Like(context.Background(), adapter.LikeRequest{}); err == nil {
		t.Errorf("expected ErrNotImplemented from Like")
	}
}
