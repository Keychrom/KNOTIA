package concrnt_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	concrntadapter "github.com/knotia-project/knotia/adapters/concrnt"
	concrntsync "github.com/knotia-project/knotia/server/concrnt"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestConcrntSyncIngestsCommunityPosts(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	const ccid = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	const timelineURI = "cckv://server.example/concrnt.world/communities/community1"
	const postURI = "cckv://" + ccid + "/concrnt.world/profiles/main/posts/p1"

	signed := func(cckv string, doc map[string]any) map[string]any {
		raw, _ := json.Marshal(doc)
		return map[string]any{
			"cckv": cckv, "document": string(raw),
			"proof": map[string]any{"type": "concrnt-ecrecover-direct", "signature": "sig-1"},
		}
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimPrefix(server.URL, "http://")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/concrnt":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "2.0", "domain": host, "csid": "ccs1", "layer": "concrnt-mainnet",
				"endpoints": map[string]string{
					"net.concrnt.core.resolve":          "/api/v2/resolve?uri={uri}",
					"net.concrnt.core.query":            "/api/v2/query{?prefix,schema,since,until,limit,order,parent,author,orderby}",
					"net.concrnt.world.timeline.recent": "/api/v2/timeline/recent{?uris,until,limit}",
				},
			})
		case "/api/v2/resolve":
			uri := r.URL.Query().Get("uri")
			switch uri {
			case "cckv://" + ccid:
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "entity", "author": ccid, "value": map[string]any{"domain": host},
					"createdAt": "2026-01-01T00:00:00Z",
				}))
			case "cckv://" + ccid + "/concrnt.world/profiles/main":
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema":    "https://schema.concrnt.world/p/main.json",
					"value":     map[string]any{"username": "Alice"},
					"createdAt": "2026-01-01T00:00:00Z",
				}))
			case postURI:
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema":      "https://schema.concrnt.world/m/markdown.json",
					"value":       map[string]any{"body": "Concrnt community post"},
					"distributes": []string{timelineURI},
					"createdAt":   "2026-12-23T11:00:00Z",
				}))
			case timelineURI:
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema":    "https://schema.concrnt.world/t/community.json",
					"value":     map[string]any{"name": "Test Community", "shortname": "test"},
					"createdAt": "2026-12-23T09:00:00Z",
				}))
			default:
				http.NotFound(w, r)
			}
		case "/api/v2/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{signed(timelineURI, map[string]any{
					"kind": "record", "key": timelineURI,
					"schema": "https://schema.concrnt.world/t/community.json",
					"value":  map[string]any{"name": "Test Community"}, "author": ccid,
					"createdAt": "2026-12-23T09:00:00Z",
				})},
				"prev": nil, "next": nil,
			})
		case "/api/v2/timeline/recent":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{
				"timestamp": "2026-12-23T11:00:00Z", "href": postURI, "source": timelineURI,
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	st := store.NewMemory()
	clock := func() time.Time { return now }
	adapter := concrntadapter.NewWithBases(server.Client(), []string{server.URL})
	mapper := interop.NewObjectMapper(clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := concrntsync.NewService(st, adapter, mapper, clock, logger)
	svc.SetServers([]string{server.URL})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ingested, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if ingested != 1 {
		t.Fatalf("ingested = %d, want 1", ingested)
	}
	post, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolConcrnt, postURI))
	if err != nil {
		t.Fatalf("concrnt post missing: %v", err)
	}
	if post.Content != "Concrnt community post" || post.Author.DisplayName != "Alice" || post.Source.Protocol != model.ProtocolConcrnt {
		t.Errorf("post = %+v author=%+v", post, post.Author)
	}
	if post.Community == nil || post.Community.Name != "Test Community" || post.Community.URI != timelineURI {
		t.Errorf("post community = %+v", post.Community)
	}
	if len(st.ListTimeline(0, model.ProtocolConcrnt)) != 1 {
		t.Errorf("concrnt timeline count = %d, want 1", len(st.ListTimeline(0, model.ProtocolConcrnt)))
	}
	ingested2, err := svc.SyncOnce(ctx)
	if err != nil {
		t.Fatalf("second SyncOnce: %v", err)
	}
	if ingested2 != 0 {
		t.Errorf("second sync ingested = %d, want 0", ingested2)
	}
}
