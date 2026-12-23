package concrnt_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	concrntadapter "github.com/knotia-project/knotia/adapters/concrnt"
	concrntsync "github.com/knotia-project/knotia/server/concrnt"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestConcrntSyncFetchesAndReconcilesReactions(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	const (
		aliceCCID   = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
		bobCCID     = "con1bobxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
		carolCCID   = "con1carolxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
		timelineURI = "cckv://server.example/concrnt.world/communities/community1"
		postURI     = "cckv://" + aliceCCID + "/concrnt.world/profiles/main/posts/p1"
	)
	signed := func(cckv string, doc map[string]any) map[string]any {
		raw, _ := json.Marshal(doc)
		return map[string]any{
			"cckv": cckv, "document": string(raw),
			"proof": map[string]any{"type": "concrnt-ecrecover-direct", "signature": "sig-1"},
		}
	}
	assocDoc := func(schema, author, shortcode, imageURL string) map[string]any {
		value := map[string]any{"profileURI": "cckv://" + author + "/concrnt.world/profiles/main"}
		if schema == "https://schema.concrnt.world/a/reaction.json" {
			value = map[string]any{"imageUrl": imageURL, "shortcode": shortcode}
		}
		return map[string]any{
			"kind": "association", "author": author, "schema": schema, "associate": postURI,
			"value": value, "createdAt": now.Format(time.RFC3339),
		}
	}

	var mu sync.Mutex
	includeReactions := true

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
					"net.concrnt.core.associations":     "/api/v2/associations{?uri,schema,variant,author,since,until,limit,order}",
				},
			})
		case "/api/v2/resolve":
			uri := r.URL.Query().Get("uri")
			switch {
			case uri == "cckv://"+bobCCID || uri == "cckv://"+carolCCID || uri == "cckv://"+aliceCCID:
				ccid := strings.TrimPrefix(uri, "cckv://")
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "entity", "author": ccid, "value": map[string]any{"domain": host},
					"createdAt": "2026-01-01T00:00:00Z",
				}))
			case strings.HasSuffix(uri, "/concrnt.world/profiles/main"):
				ccid := strings.TrimPrefix(strings.TrimSuffix(uri, "/concrnt.world/profiles/main"), "cckv://")
				username := "user"
				switch ccid {
				case aliceCCID:
					username = "Alice"
				case bobCCID:
					username = "Bob"
				case carolCCID:
					username = "Carol"
				}
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": ccid,
					"schema": "https://schema.concrnt.world/p/main.json",
					"value":  map[string]any{"username": username}, "createdAt": "2026-01-01T00:00:00Z",
				}))
			case uri == postURI:
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": aliceCCID,
					"schema":      "https://schema.concrnt.world/m/markdown.json",
					"value":       map[string]any{"body": "Concrnt post with reactions"},
					"distributes": []string{timelineURI},
					"createdAt":   "2026-12-24T11:00:00Z",
				}))
			case uri == timelineURI:
				_ = json.NewEncoder(w).Encode(signed(uri, map[string]any{
					"kind": "record", "key": uri, "author": aliceCCID,
					"schema": "https://schema.concrnt.world/t/community.json",
					"value":  map[string]any{"name": "Test Community"}, "createdAt": "2026-12-24T09:00:00Z",
				}))
			default:
				http.NotFound(w, r)
			}
		case "/api/v2/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{signed(timelineURI, map[string]any{
					"kind": "record", "key": timelineURI,
					"schema": "https://schema.concrnt.world/t/community.json",
					"value":  map[string]any{"name": "Test Community"}, "author": aliceCCID,
					"createdAt": "2026-12-24T09:00:00Z",
				})},
				"prev": nil, "next": nil,
			})
		case "/api/v2/timeline/recent":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{
				"timestamp": "2026-12-24T11:00:00Z", "href": postURI, "source": timelineURI,
			}})
		case "/api/v2/associations":
			mu.Lock()
			include := includeReactions
			mu.Unlock()
			items := []any{}
			if include {
				items = append(items,
					map[string]any{
						"ccfs":     "ccfs://assoc/like-1",
						"document": string(mustJSON(t, assocDoc("https://schema.concrnt.world/a/like.json", bobCCID, "", ""))),
					},
					map[string]any{
						"ccfs":     "ccfs://assoc/reaction-1",
						"document": string(mustJSON(t, assocDoc("https://schema.concrnt.world/a/reaction.json", carolCCID, "🔥", "https://cdn.example/fire.png"))),
					},
				)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "prev": nil, "next": nil})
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
	if _, err := svc.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	post, err := st.GetPost(interop.CanonicalRemoteID(model.ProtocolConcrnt, postURI))
	if err != nil {
		t.Fatalf("concrnt post missing: %v", err)
	}
	summary := st.SummarizeReactions(post.ID)
	if summary.Likes != 1 || summary.Emojis["🔥"] != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.EmojiURLs["🔥"] != "https://cdn.example/fire.png" {
		t.Errorf("emoji urls = %+v", summary.EmojiURLs)
	}
	bucket := summary.ByProtocol["concrnt"]
	if bucket.Likes != 1 || bucket.Emojis["🔥"] != 1 {
		t.Errorf("concrnt bucket = %+v", bucket)
	}
	reactions := st.ListReactions(post.ID)
	foundCarol := false
	for _, r := range reactions {
		if r.Actor.ID == carolCCID && r.Kind == model.ReactionKindEmoji && r.Emoji == "🔥" && r.SourceObjectID == "ccfs://assoc/reaction-1" {
			foundCarol = true
		}
	}
	if !foundCarol {
		t.Errorf("carol reaction missing: %+v", reactions)
	}

	// Associations removed on Concrnt are reconciled out of the local store.
	mu.Lock()
	includeReactions = false
	mu.Unlock()
	if _, err := svc.SyncOnce(ctx); err != nil {
		t.Fatalf("second SyncOnce: %v", err)
	}
	summary = st.SummarizeReactions(post.ID)
	if summary.Likes != 0 || len(summary.Emojis) != 0 {
		t.Errorf("summary after reconciliation = %+v", summary)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
