package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st := store.NewMemory()
	alice := &model.Account{
		ID: "urn:knotia:user:1", Username: "alice", Handle: "@alice@example.test",
		DisplayName: "Alice", Role: model.RoleAdmin, CreatedAt: now,
	}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	hash, err := auth.HashPassword("password123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if err := st.SetPassword(alice.ID, hash); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	sessionToken, _ := st.CreateSession(alice.ID, now, time.Hour)
	apiToken, apiMeta := st.CreateAPIToken(alice.ID, "cli", now)

	post := &model.Post{
		ID: "urn:knotia:post:1", Author: model.AuthorFromAccount(alice), Content: "persisted",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "urn:knotia:post:1", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	if err := st.CreatePost(post); err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	st.AddReaction(&model.Reaction{ID: "urn:knotia:reaction:1", PostID: post.ID, Actor: model.AuthorFromAccount(alice), Kind: model.ReactionKindLike, Protocol: model.ProtocolKnotia, CreatedAt: now})
	st.AddFollow(&model.Follow{ID: "urn:knotia:follow:1", Follower: model.AuthorFromAccount(alice), Followee: model.Author{Protocol: model.ProtocolKnotia, ID: "urn:knotia:user:2"}, Protocol: model.ProtocolKnotia, CreatedAt: now})
	st.AddNotification(&model.Notification{ID: "urn:knotia:notif:1", AccountID: alice.ID, Type: model.NotificationLike, PostID: post.ID, Actor: model.Author{Protocol: model.ProtocolKnotia, ID: "urn:knotia:user:2"}, CreatedAt: now})
	st.AddDelivery(model.Delivery{ID: "urn:knotia:delivery:1", AccountID: alice.ID, Protocol: model.ProtocolKnotia, Capability: "create", Status: model.DeliveryDelivered, CreatedAt: now})

	path := filepath.Join(t.TempDir(), "nested", "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}

	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}

	got, err := loaded.GetAccount(alice.ID)
	if err != nil || got.Username != "alice" || got.Role != model.RoleAdmin {
		t.Fatalf("loaded account = %+v, err = %v", got, err)
	}
	loadedHash, err := loaded.GetPasswordHash(alice.ID)
	if err != nil || !auth.VerifyPassword("password123", loadedHash) {
		t.Errorf("password not persisted correctly (err=%v)", err)
	}
	sess, err := loaded.GetSession(sessionToken)
	if err != nil || sess.AccountID != alice.ID {
		t.Errorf("session not persisted: %+v err=%v", sess, err)
	}
	meta, ok := loaded.FindAPIToken(apiToken)
	if !ok || meta.ID != apiMeta.ID || meta.AccountID != alice.ID {
		t.Errorf("api token not persisted: %+v ok=%v", meta, ok)
	}
	if list := loaded.ListAPITokens(alice.ID); len(list) != 1 {
		t.Errorf("token list = %+v", list)
	}
	p, err := loaded.GetPost(post.ID)
	if err != nil || p.Content != "persisted" || p.Author.ID != alice.ID {
		t.Errorf("post not persisted: %+v err=%v", p, err)
	}
	if summary := loaded.SummarizeReactions(post.ID); summary.Likes != 1 {
		t.Errorf("reaction not persisted: %+v", summary)
	}
	if !loaded.IsFollowing("urn:knotia:user:1", "urn:knotia:user:2") {
		t.Errorf("follow not persisted")
	}
	if n := loaded.ListNotifications(alice.ID); len(n) != 1 {
		t.Errorf("notifications not persisted: %+v", n)
	}
	if d := loaded.ListDeliveries(alice.ID); len(d) != 1 || d[0].ID != "urn:knotia:delivery:1" {
		t.Errorf("deliveries not persisted: %+v", d)
	}

	// Loading a missing file is a no-op.
	empty := store.NewMemory()
	if err := empty.LoadFromFile(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Errorf("missing state file should not error: %v", err)
	}
}
