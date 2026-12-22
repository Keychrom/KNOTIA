package activitypub_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/knotia-project/knotia/adapters/activitypub"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func TestFetchPost(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "" {
			t.Errorf("missing Accept header")
		}
		w.Header().Set("Content-Type", "application/activity+json")
		_, _ = w.Write([]byte(`{
			"id": "` + srv.URL + `/notes/1",
			"type": "Note",
			"attributedTo": "` + srv.URL + `/users/alice",
			"content": "<p>Hello<br>world &amp; friends</p>",
			"summary": "cw",
			"published": "2026-12-22T10:00:00Z",
			"to": ["https://www.w3.org/ns/activitystreams#Public"],
			"attachment": [{"url": "` + srv.URL + `/media/1.png", "mediaType": "image/png", "name": "alt"}],
			"tag": [{"type": "Hashtag", "name": "#knotia", "href": "` + srv.URL + `/tags/knotia"}]
		}`))
	}))
	defer srv.Close()

	a := activitypub.NewWithClient(srv.Client())
	post, err := a.FetchPost(context.Background(), srv.URL+"/notes/1")
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Protocol != model.ProtocolActivityPub {
		t.Errorf("protocol = %q", post.Protocol)
	}
	if post.ObjectID != srv.URL+"/notes/1" {
		t.Errorf("object id = %q", post.ObjectID)
	}
	if post.Content != "Hello\nworld & friends" {
		t.Errorf("content = %q", post.Content)
	}
	if post.Visibility != model.VisibilityPublic {
		t.Errorf("visibility = %q, want public", post.Visibility)
	}
	if post.Author.ID != srv.URL+"/users/alice" {
		t.Errorf("author id = %q", post.Author.ID)
	}
	if len(post.Attachments) != 1 || post.Attachments[0].Description != "alt" {
		t.Errorf("attachments = %+v", post.Attachments)
	}
	if len(post.Tags) != 1 || post.Tags[0].Name != "#knotia" {
		t.Errorf("tags = %+v", post.Tags)
	}
	if post.CreatedAt.Format("2006-01-02T15:04:05Z") != "2026-12-22T10:00:00Z" {
		t.Errorf("created_at = %v", post.CreatedAt)
	}
}

func TestFetchProfileByURL(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/activity+json")
		_, _ = w.Write([]byte(`{
			"id": "` + srv.URL + `/users/alice",
			"type": "Person",
			"preferredUsername": "alice",
			"name": "Alice",
			"summary": "<p>Hello <b>fediverse</b></p>",
			"icon": {"type": "Image", "url": "` + srv.URL + `/avatar.png"}
		}`))
	}))
	defer srv.Close()

	a := activitypub.NewWithClient(srv.Client())
	profile, err := a.FetchProfile(context.Background(), srv.URL+"/users/alice")
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.ID != srv.URL+"/users/alice" {
		t.Errorf("id = %q", profile.ID)
	}
	if profile.DisplayName != "Alice" {
		t.Errorf("display name = %q", profile.DisplayName)
	}
	if profile.Bio != "Hello fediverse" {
		t.Errorf("bio = %q", profile.Bio)
	}
	if profile.AvatarURL != srv.URL+"/avatar.png" {
		t.Errorf("avatar = %q", profile.AvatarURL)
	}
	if profile.Handle == "" || profile.Instance != "127.0.0.1" {
		t.Errorf("handle=%q instance=%q", profile.Handle, profile.Instance)
	}
}

func TestCapabilitiesAndUnimplementedWrites(t *testing.T) {
	a := activitypub.New()
	caps, err := a.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if caps.Level("emoji_reaction") != "partial" {
		t.Errorf("emoji_reaction = %q, want partial", caps.Level("emoji_reaction"))
	}
	if caps.SupportsVisibility(model.VisibilityPrivate) {
		t.Errorf("ActivityPub must not claim to support private visibility")
	}
	if !caps.SupportsVisibility(model.VisibilityFollowers) {
		t.Errorf("ActivityPub should support followers visibility")
	}
	if _, err := a.Like(context.Background(), adapter.LikeRequest{}); err == nil {
		t.Errorf("expected ErrNotImplemented from Like")
	}
}
