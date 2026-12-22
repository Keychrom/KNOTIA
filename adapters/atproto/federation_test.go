package atproto_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

type createdRecord struct {
	Repo       string
	Collection string
	Record     map[string]any
}

type mockATProto struct {
	server *httptest.Server

	mu           sync.Mutex
	records      []createdRecord
	deleted      []map[string]any
	sessionCalls int
	refreshCalls int
	expireNext   bool
}

func newMockATProto(t *testing.T) *mockATProto {
	t.Helper()
	m := &mockATProto{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeJSON := func(status int, v any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		unauthorized := func() { writeJSON(http.StatusUnauthorized, map[string]any{"error": "AuthenticationRequired"}) }

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/xrpc/com.atproto.identity.resolveHandle":
			handle := r.URL.Query().Get("handle")
			names := map[string]string{"alice.example": "did:plc:alice", "bob.example": "did:plc:bob", "odd.example": "did:plc:other"}
			did, ok := names[handle]
			if !ok {
				writeJSON(http.StatusBadRequest, map[string]any{"error": "InvalidRequest", "message": "Unable to resolve handle"})
				return
			}
			writeJSON(200, map[string]any{"did": did})

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/did:plc:"):
			did := strings.TrimPrefix(r.URL.Path, "/")
			docs := map[string]map[string]any{
				"did:plc:alice": {"id": "did:plc:alice", "alsoKnownAs": []string{"at://alice.example"}, "service": []map[string]string{{"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": srv.URL}}},
				"did:plc:bob":   {"id": "did:plc:bob", "alsoKnownAs": []string{"at://bob.example"}, "service": []map[string]string{{"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": srv.URL}}},
				"did:plc:carol": {"id": "did:plc:carol", "alsoKnownAs": []string{"at://odd.example"}, "service": []map[string]string{{"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": srv.URL}}},
			}
			doc, ok := docs[did]
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(200, doc)

		case r.Method == http.MethodGet && r.URL.Path == "/xrpc/app.bsky.actor.getProfile":
			actor := r.URL.Query().Get("actor")
			if actor == "alice.example" || actor == "did:plc:alice" {
				writeJSON(200, map[string]any{"did": "did:plc:alice", "handle": "alice.example", "displayName": "Alice"})
				return
			}
			writeJSON(400, map[string]any{"error": "ProfileNotFound"})

		case r.Method == http.MethodGet && r.URL.Path == "/xrpc/app.bsky.feed.getPosts":
			uri := r.URL.Query().Get("uris")
			m.postsFor(uri, srv.URL, writeJSON)
			return

		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.server.createSession":
			m.mu.Lock()
			m.sessionCalls++
			m.mu.Unlock()
			var req struct {
				Identifier string `json:"identifier"`
				Password   string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if (req.Identifier == "alice.example" || req.Identifier == "did:plc:alice") && req.Password == "app-password" {
				writeJSON(200, map[string]any{"accessJwt": "access-1", "refreshJwt": "refresh-1", "handle": "alice.example", "did": "did:plc:alice"})
				return
			}
			unauthorized()

		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.server.refreshSession":
			m.mu.Lock()
			m.refreshCalls++
			m.mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer refresh-1" {
				unauthorized()
				return
			}
			writeJSON(200, map[string]any{"accessJwt": "access-2", "refreshJwt": "refresh-2", "handle": "alice.example", "did": "did:plc:alice"})

		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.repo.createRecord":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer access-1" && auth != "Bearer access-2" {
				unauthorized()
				return
			}
			m.mu.Lock()
			if m.expireNext && auth == "Bearer access-1" {
				m.expireNext = false
				m.mu.Unlock()
				unauthorized()
				return
			}
			var req struct {
				Repo       string         `json:"repo"`
				Collection string         `json:"collection"`
				Record     map[string]any `json:"record"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			m.records = append(m.records, createdRecord{Repo: req.Repo, Collection: req.Collection, Record: req.Record})
			idx := len(m.records)
			m.mu.Unlock()
			writeJSON(200, map[string]any{
				"uri": fmt.Sprintf("at://%s/%s/rkey%d", req.Repo, req.Collection, idx),
				"cid": "cid-new",
			})

		case r.Method == http.MethodPost && r.URL.Path == "/xrpc/com.atproto.repo.deleteRecord":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer access-1" && auth != "Bearer access-2" {
				unauthorized()
				return
			}
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			m.mu.Lock()
			m.deleted = append(m.deleted, req)
			m.mu.Unlock()
			writeJSON(200, map[string]any{})

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	m.server = srv
	return m
}

func (m *mockATProto) postsFor(uri, serverURL string, writeJSON func(int, any)) {
	author := map[string]any{"did": "did:plc:alice", "handle": "alice.example"}
	switch uri {
	case "at://did:plc:alice/app.bsky.feed.post/parent":
		writeJSON(200, map[string]any{"posts": []map[string]any{{
			"uri": uri, "cid": "cid-parent", "author": author,
			"record": map[string]any{"$type": "app.bsky.feed.post", "text": "Parent", "createdAt": "2026-12-22T10:00:00Z"},
		}}})
	case "at://did:plc:alice/app.bsky.feed.post/child":
		writeJSON(200, map[string]any{"posts": []map[string]any{{
			"uri": uri, "cid": "cid-child", "author": author,
			"record": map[string]any{
				"$type": "app.bsky.feed.post", "text": "Child", "createdAt": "2026-12-22T10:05:00Z",
				"reply": map[string]any{
					"root":   map[string]string{"uri": "at://did:plc:alice/app.bsky.feed.post/root", "cid": "cid-root"},
					"parent": map[string]string{"uri": "at://did:plc:alice/app.bsky.feed.post/parent", "cid": "cid-parent"},
				},
			},
		}}})
	case "at://did:plc:bob/app.bsky.feed.post/post1":
		writeJSON(200, map[string]any{"posts": []map[string]any{{
			"uri": uri, "cid": "cid-post1", "author": map[string]any{"did": "did:plc:bob", "handle": "bob.example"},
			"record": map[string]any{
				"$type": "app.bsky.feed.post", "text": "Hello #knotia", "createdAt": "2026-12-22T11:00:00Z",
				"facets": []map[string]any{{
					"index":    map[string]int{"byteStart": 6, "byteEnd": 13},
					"features": []map[string]any{{"$type": "app.bsky.richtext.facet#tag", "tag": "knotia"}},
				}},
				"embed": map[string]any{
					"$type":  "app.bsky.embed.record",
					"record": map[string]string{"uri": "at://did:plc:alice/app.bsky.feed.post/quoted", "cid": "cid-quoted"},
				},
			},
		}}})
	default:
		writeJSON(200, map[string]any{"posts": []any{}})
	}
}

func TestATProtoIdentityProofs(t *testing.T) {
	mock := newMockATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	ctx := context.Background()

	if err := a.VerifyOwnership(ctx, "alice.example", model.Proof{Method: "atproto-did"}); err != nil {
		t.Fatalf("VerifyOwnership(handle): %v", err)
	}
	if err := a.VerifyOwnership(ctx, "did:plc:alice", model.Proof{Method: "atproto-did"}); err != nil {
		t.Fatalf("VerifyOwnership(DID): %v", err)
	}
	if err := a.VerifyOwnership(ctx, "alice.example", model.Proof{Method: "http-get"}); err == nil {
		t.Errorf("unsupported proof method should fail")
	}
	if err := a.VerifyOwnership(ctx, "nobody.example", model.Proof{Method: "atproto-did"}); err == nil {
		t.Errorf("unknown handle should fail")
	}
	// DID document lists odd.example but that handle resolves to another DID.
	if err := a.VerifyOwnership(ctx, "did:plc:carol", model.Proof{Method: "atproto-did"}); err == nil {
		t.Errorf("bidirectional handle/DID mismatch should fail")
	}
}

func TestATProtoSessionWritesAndRefresh(t *testing.T) {
	mock := newMockATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, Handle: "@alice@social.example", LocalAccountID: accountID}

	// Wrong password.
	if _, _, _, err := a.CreateSession(ctx, accountID, "alice.example", "wrong"); !errors.Is(err, adapter.ErrUnauthorized) {
		t.Errorf("wrong password err = %v, want ErrUnauthorized", err)
	}
	did, handle, pds, err := a.CreateSession(ctx, accountID, "alice.example", "app-password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if did != "did:plc:alice" || handle != "alice.example" || pds != mock.server.URL {
		t.Errorf("session = did %q handle %q pds %q", did, handle, pds)
	}

	lastRecord := func() createdRecord {
		t.Helper()
		mock.mu.Lock()
		defer mock.mu.Unlock()
		if len(mock.records) == 0 {
			t.Fatalf("no records created")
		}
		return mock.records[len(mock.records)-1]
	}

	// Publish a top-level post with hashtag facets.
	res, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Hello Bluesky #knotia", Visibility: model.VisibilityPublic})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if !res.Delivered || !strings.HasPrefix(res.ObjectID, "at://did:plc:alice/app.bsky.feed.post/") {
		t.Errorf("publish result = %+v", res)
	}
	rec := lastRecord()
	if rec.Repo != "did:plc:alice" || rec.Collection != "app.bsky.feed.post" || rec.Record["text"] != "Hello Bluesky #knotia" {
		t.Errorf("post record = %+v", rec)
	}
	facets, _ := rec.Record["facets"].([]any)
	if len(facets) != 1 {
		t.Fatalf("facets = %v", rec.Record["facets"])
	}
	facet := facets[0].(map[string]any)
	feat := facet["features"].([]any)[0].(map[string]any)
	if feat["tag"] != "knotia" || feat["$type"] != "app.bsky.richtext.facet#tag" {
		t.Errorf("facet feature = %v", feat)
	}

	// Non-public visibility and overlong text are rejected.
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "followers", Visibility: model.VisibilityFollowers}); !errors.Is(err, adapter.ErrVisibilityUnsupported) {
		t.Errorf("followers visibility err = %v, want ErrVisibilityUnsupported", err)
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat("a", 301), Visibility: model.VisibilityPublic}); err == nil {
		t.Errorf("overlong post should fail")
	}

	// Reply to a top-level parent and to a nested child (thread root).
	parentURI := "at://did:plc:alice/app.bsky.feed.post/parent"
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Reply", Visibility: model.VisibilityPublic, InReplyTo: &adapter.ExternalRef{Identifier: parentURI}}); err != nil {
		t.Fatalf("reply publish: %v", err)
	}
	replyRec := lastRecord()
	reply := replyRec.Record["reply"].(map[string]any)
	parentRef := reply["parent"].(map[string]any)
	rootRef := reply["root"].(map[string]any)
	if parentRef["uri"] != parentURI || parentRef["cid"] != "cid-parent" || rootRef["uri"] != parentURI || rootRef["cid"] != "cid-parent" {
		t.Errorf("reply refs = %+v", reply)
	}
	childURI := "at://did:plc:alice/app.bsky.feed.post/child"
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Nested reply", Visibility: model.VisibilityPublic, InReplyTo: &adapter.ExternalRef{Identifier: childURI}}); err != nil {
		t.Fatalf("nested reply publish: %v", err)
	}
	nested := lastRecord().Record["reply"].(map[string]any)
	if root := nested["root"].(map[string]any); root["uri"] != "at://did:plc:alice/app.bsky.feed.post/root" || root["cid"] != "cid-root" {
		t.Errorf("nested root = %+v", root)
	}

	// Quote post embed.
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "Quote", Visibility: model.VisibilityPublic, Quoted: &adapter.ExternalRef{Identifier: "at://did:plc:alice/app.bsky.feed.post/child"}}); err != nil {
		t.Fatalf("quote publish: %v", err)
	}
	embed := lastRecord().Record["embed"].(map[string]any)
	if embed["$type"] != "app.bsky.embed.record" || embed["record"].(map[string]any)["cid"] != "cid-child" {
		t.Errorf("embed = %+v", embed)
	}

	// Like and repost.
	if _, err := a.Like(ctx, adapter.LikeRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: parentURI}}); err != nil {
		t.Fatalf("Like: %v", err)
	}
	likeRec := lastRecord()
	if likeRec.Collection != "app.bsky.feed.like" || likeRec.Record["subject"].(map[string]any)["cid"] != "cid-parent" {
		t.Errorf("like record = %+v", likeRec)
	}
	if _, err := a.Repost(ctx, adapter.RepostRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: parentURI}}); err != nil {
		t.Fatalf("Repost: %v", err)
	}
	if r := lastRecord(); r.Collection != "app.bsky.feed.repost" {
		t.Errorf("repost record = %+v", r)
	}

	// Follow by DID.
	if _, err := a.Follow(ctx, adapter.FollowRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: "did:plc:bob"}}); err != nil {
		t.Fatalf("Follow: %v", err)
	}
	if f := lastRecord(); f.Collection != "app.bsky.graph.follow" || f.Record["subject"] != "did:plc:bob" {
		t.Errorf("follow record = %+v", f)
	}

	// Emoji reactions are unsupported natively.
	if _, err := a.React(ctx, adapter.ReactRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: parentURI}, Emoji: "🔥"}); !errors.Is(err, adapter.ErrCapabilityUnsupported) {
		t.Errorf("React err = %v, want ErrCapabilityUnsupported", err)
	}

	// Session refresh on 401.
	mock.mu.Lock()
	mock.expireNext = true
	mock.mu.Unlock()
	if _, err := a.Like(ctx, adapter.LikeRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: parentURI}}); err != nil {
		t.Fatalf("Like with expired access token: %v", err)
	}
	if mock.refreshCalls != 1 {
		t.Errorf("refresh calls = %d, want 1", mock.refreshCalls)
	}

	// Delete parses collection/rkey from the at:// URI.
	if _, err := a.Delete(ctx, adapter.DeleteRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: "at://did:plc:alice/app.bsky.feed.post/rkey1"}}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	mock.mu.Lock()
	if len(mock.deleted) != 1 || mock.deleted[0]["collection"] != "app.bsky.feed.post" || mock.deleted[0]["rkey"] != "rkey1" {
		t.Errorf("deleted = %+v", mock.deleted)
	}
	mock.mu.Unlock()

	// DeleteSession removes the session.
	a.DeleteSession(accountID)
	if _, err := a.Like(ctx, adapter.LikeRequest{Actor: actor, Target: adapter.ExternalRef{Identifier: parentURI}}); !errors.Is(err, adapter.ErrUnauthorized) {
		t.Errorf("like without session err = %v, want ErrUnauthorized", err)
	}
}

func TestATProtoFetchPostLexiconMapping(t *testing.T) {
	mock := newMockATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	post, err := a.FetchPost(context.Background(), "at://did:plc:bob/app.bsky.feed.post/post1")
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Content != "Hello #knotia" || post.Author.ID != "did:plc:bob" || post.SignatureReference != "cid-post1" {
		t.Errorf("post = %+v", post)
	}
	if len(post.Tags) != 1 || post.Tags[0].Name != "#knotia" {
		t.Errorf("tags = %+v", post.Tags)
	}
	if post.QuotedPostID != "at://did:plc:alice/app.bsky.feed.post/quoted" {
		t.Errorf("quoted = %q", post.QuotedPostID)
	}
	if post.CreatedAt.Format(time.RFC3339) != "2026-12-22T11:00:00Z" {
		t.Errorf("created = %v", post.CreatedAt)
	}
	_ = io.Discard
}
