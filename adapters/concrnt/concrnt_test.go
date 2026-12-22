package concrnt_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/adapters/concrnt"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func signedDoc(t *testing.T, cckv string, doc map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	return map[string]any{
		"cckv":     cckv,
		"document": string(raw),
		"proof":    map[string]any{"type": "concrnt-ecrecover-direct", "signature": "sig-123"},
	}
}

func TestConcrntAdapterReads(t *testing.T) {
	const ccid = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	const postURI = "cckv://" + ccid + "/concrnt.world/profiles/main/posts/abc123"
	const timelineURI = "cckv://server.example/concrnt.world/communities/community1"

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimPrefix(server.URL, "http://")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/concrnt":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "2.0", "domain": host, "csid": "ccs1test", "layer": "concrnt-mainnet",
				"endpoints": map[string]string{
					"net.concrnt.core.resolve":          "/api/v2/resolve?uri={uri}",
					"net.concrnt.core.query":            "/api/v2/query{?prefix,schema,since,until,limit,order,parent,author,orderby}",
					"net.concrnt.core.commit":           "/api/v2/commit",
					"net.concrnt.world.timeline.recent": "/api/v2/timeline/recent{?uris,until,limit}",
				},
			})
		case "/api/v2/resolve":
			uri := r.URL.Query().Get("uri")
			switch {
			case uri == "cckv://"+ccid:
				_ = json.NewEncoder(w).Encode(signedDoc(t, uri, map[string]any{
					"kind": "entity", "author": ccid, "schema": "https://schema.concrnt.net/entity.json",
					"value": map[string]any{"domain": host}, "createdAt": "2026-01-01T00:00:00Z",
				}))
			case uri == "cckv://"+ccid+"/concrnt.world/profiles/main":
				_ = json.NewEncoder(w).Encode(signedDoc(t, uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema":    "https://schema.concrnt.world/p/main.json",
					"value":     map[string]any{"username": "Alice", "description": "hello", "avatar": "https://cdn.example/a.png"},
					"createdAt": "2026-01-01T00:00:00Z",
				}))
			case uri == postURI:
				_ = json.NewEncoder(w).Encode(signedDoc(t, uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema":      "https://schema.concrnt.world/m/markdown.json",
					"value":       map[string]any{"body": "Hello from Concrnt #knotia"},
					"distributes": []string{timelineURI},
					"createdAt":   "2026-12-23T10:00:00Z",
				}))
			case uri == timelineURI:
				_ = json.NewEncoder(w).Encode(signedDoc(t, uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema": "https://schema.concrnt.world/t/community.json",
					"value": map[string]any{
						"name": "Test Community", "shortname": "test", "description": "desc",
						"banner": "https://cdn.example/banner.png",
					},
					"createdAt": "2026-12-23T09:00:00Z",
				}))
			default:
				http.NotFound(w, r)
			}
		case "/api/v2/commit":
			if r.Method != http.MethodPost {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"document": body["document"], "proof": body["proof"],
				"cckv": "cckv://" + ccid + "/concrnt.world/profiles/main/posts/new",
			})
		case "/api/v2/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{signedDoc(t, timelineURI, map[string]any{
					"kind": "record", "key": timelineURI,
					"schema": "https://schema.concrnt.world/t/community.json",
					"value":  map[string]any{"name": "Test Community", "description": "desc"},
					"author": ccid, "createdAt": "2026-12-23T09:00:00Z",
				})},
				"prev": nil, "next": nil,
			})
		case "/api/v2/timeline/recent":
			if !strings.Contains(r.URL.Query().Get("uris"), timelineURI) {
				t.Errorf("timeline uris = %q", r.URL.Query().Get("uris"))
			}
			_ = json.NewEncoder(w).Encode([]any{map[string]any{
				"timestamp": "2026-12-23T10:00:00Z", "href": postURI, "source": timelineURI,
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	a := concrnt.NewWithBases(server.Client(), []string{server.URL})
	ctx := context.Background()

	profile, err := a.FetchProfile(ctx, "concrnt:"+ccid)
	if err != nil {
		t.Fatalf("FetchProfile: %v", err)
	}
	if profile.Protocol != model.ProtocolConcrnt || profile.ID != ccid || profile.DisplayName != "Alice" || profile.AvatarURL == "" {
		t.Errorf("profile = %+v", profile)
	}
	if profile.Instance != strings.TrimPrefix(server.URL, "http://") {
		t.Errorf("profile instance = %q", profile.Instance)
	}

	post, err := a.FetchPost(ctx, postURI)
	if err != nil {
		t.Fatalf("FetchPost: %v", err)
	}
	if post.Content != "Hello from Concrnt #knotia" || post.Author.ID != ccid || post.Author.DisplayName != "Alice" {
		t.Errorf("post = %+v author=%+v", post, post.Author)
	}
	if len(post.Tags) != 1 || post.Tags[0].Name != "#knotia" {
		t.Errorf("post tags = %+v", post.Tags)
	}
	if post.SignatureReference != "sig-123" || post.Visibility != model.VisibilityPublic {
		t.Errorf("post metadata = %+v", post)
	}
	if post.Community == nil || post.Community.URI != timelineURI || post.Community.Name != "Test Community" || post.Community.Banner == "" {
		t.Errorf("post community = %+v", post.Community)
	}

	communities, err := a.ListCommunities(ctx, server.URL)
	if err != nil {
		t.Fatalf("ListCommunities: %v", err)
	}
	if len(communities) != 1 || communities[0].URI != timelineURI || communities[0].Name != "Test Community" {
		t.Errorf("communities = %+v", communities)
	}
	entries, err := a.TimelineRecent(ctx, server.URL, []string{timelineURI}, 10)
	if err != nil || len(entries) != 1 || entries[0].Href != postURI {
		t.Errorf("recent entries = %+v err=%v", entries, err)
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{}); err == nil {
		t.Errorf("Publish should be unsupported")
	}

	// Client-signed document commit forwards to the author's home server.
	docJSON, _ := json.Marshal(map[string]any{
		"kind": "record", "key": "cckv://" + ccid + "/concrnt.world/profiles/main/posts/new",
		"schema": "https://schema.concrnt.world/m/markdown.json",
		"value":  map[string]any{"body": "hello"}, "author": ccid,
		"distributes": []string{timelineURI}, "createdAt": "2026-12-23T10:00:00Z",
	})
	envelope, _ := json.Marshal(map[string]any{
		"document": string(docJSON),
		"proof": map[string]any{
			"type": "concrnt-ecrecover-direct", "signature": strings.Repeat("ab", 65),
		},
	})
	result, err := a.Commit(ctx, envelope)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if !strings.Contains(string(result), "profiles/main/posts/new") {
		t.Errorf("commit result = %s", result)
	}
	// CIP-13 subkey proofs referencing the author's Enact document are accepted.
	subkeyEnvelope, _ := json.Marshal(map[string]any{
		"document": string(docJSON),
		"proof": map[string]any{
			"type": "concrnt-ecrecover-subkey", "signature": strings.Repeat("cd", 65),
			"key": "cckv://" + ccid + "/keys/cck1subkey",
		},
	})
	if _, err := a.Commit(ctx, subkeyEnvelope); err != nil {
		t.Errorf("Commit subkey: %v", err)
	}
	// A subkey proof pointing at another owner's key document is rejected.
	badSubkey, _ := json.Marshal(map[string]any{
		"document": string(docJSON),
		"proof": map[string]any{
			"type": "concrnt-ecrecover-subkey", "signature": strings.Repeat("cd", 65),
			"key": "cckv://con1other/keys/cck1subkey",
		},
	})
	if _, err := a.Commit(ctx, badSubkey); err == nil {
		t.Errorf("subkey proof with foreign key document should be rejected")
	}
}
