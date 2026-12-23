package concrnt_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/concrnt"
	"github.com/knotia-project/knotia/server/model"
)

func TestCommittedPostMapsSignedDocument(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	a := concrnt.NewWithOptions(srv.Client(), srv.URL)
	const ccid = "con1alicexxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	const postKey = "cckv://" + ccid + "/concrnt.world/profiles/main/posts/knotia-test"
	doc := map[string]any{
		"kind": "record", "key": postKey,
		"schema": "https://schema.concrnt.world/m/markdown.json",
		"value":  map[string]any{"body": "hello from commit", "emojis": map[string]any{}},
		"author": ccid,
		"distributes": []string{
			"cckv://" + ccid + "/concrnt.world/profiles/main/home-timeline",
			"cckv://server.example/concrnt.world/communities/arrival",
		},
		"createdAt": "2026-12-24T12:00:00Z",
	}
	docRaw, _ := json.Marshal(doc)
	envelope, _ := json.Marshal(map[string]any{
		"document": string(docRaw),
		"proof": map[string]any{
			"type": "concrnt-ecrecover-subkey", "signature": strings.Repeat("ab", 65),
			"key": "cckv://" + ccid + "/keys/ck1",
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rp, err := a.CommittedPost(ctx, envelope)
	if err != nil {
		t.Fatalf("CommittedPost: %v", err)
	}
	if rp.Protocol != model.ProtocolConcrnt || rp.ObjectID != postKey || rp.Content != "hello from commit" {
		t.Errorf("rp = %+v", rp)
	}
	if rp.Author.ID != ccid {
		t.Errorf("author = %+v", rp.Author)
	}
	if rp.Community == nil || rp.Community.URI != "cckv://server.example/concrnt.world/communities/arrival" || rp.Community.Protocol != model.ProtocolConcrnt {
		t.Errorf("community = %+v", rp.Community)
	}
	if rp.CreatedAt.UTC().Format(time.RFC3339) != "2026-12-24T12:00:00Z" {
		t.Errorf("createdAt = %v", rp.CreatedAt)
	}
}

func TestCommittedPostRejectsMalformedEnvelope(t *testing.T) {
	a := concrnt.NewWithOptions(nil, "http://127.0.0.1:1")
	if _, err := a.CommittedPost(context.Background(), []byte(`{"document":""}`)); err == nil {
		t.Errorf("empty document should fail")
	}
	if _, err := a.CommittedPost(context.Background(), []byte(`{"document":"{}"}`)); err == nil {
		t.Errorf("document without key should fail")
	}
}
