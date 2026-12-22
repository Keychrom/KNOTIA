package store_test

import (
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestPruneProtocolPostsKeepsNewestAndLocalPosts(t *testing.T) {
	st := store.NewMemory()
	base := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

	// Local KNOTIA posts must never be pruned.
	local := &model.Post{
		ID: "urn:knotia:local:1", Content: "local", Visibility: model.VisibilityPublic,
		CreatedAt: base.Add(-10 * time.Hour),
		Author:    model.Author{Protocol: model.ProtocolKnotia, LocalAccountID: "acct"},
		Source:    model.Source{Protocol: model.ProtocolKnotia},
	}
	if err := st.CreatePost(local); err != nil {
		t.Fatalf("CreatePost local: %v", err)
	}
	// Remote AT Protocol posts with old/new timestamps.
	for i := 0; i < 4; i++ {
		p := &model.Post{
			ID: "urn:knotia:object:atp" + string(rune('a'+i)), Content: "remote",
			Visibility: model.VisibilityPublic, CreatedAt: base.Add(time.Duration(i) * time.Hour),
			Author: model.Author{Protocol: model.ProtocolATProto, ID: "did:plc:x"},
			Source: model.Source{Protocol: model.ProtocolATProto, SourceObjectID: "at://x"},
		}
		if err := st.CreatePost(p); err != nil {
			t.Fatalf("CreatePost remote: %v", err)
		}
	}
	if removed := st.PruneProtocolPosts(model.ProtocolATProto, 2); removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	posts := st.ListTimeline(0, model.ProtocolATProto)
	if len(posts) != 2 {
		t.Fatalf("remaining atproto posts = %d, want 2", len(posts))
	}
	if posts[0].Content != "remote" || !posts[0].CreatedAt.Equal(base.Add(3*time.Hour)) {
		t.Errorf("newest post not retained first: %+v", posts[0])
	}
	if _, err := st.GetPost(local.ID); err != nil {
		t.Errorf("local post was pruned: %v", err)
	}
}
