package store_test

import (
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestRedirectFolloweeAndAccountMoved(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	alice := &model.Account{ID: "alice", Username: "alice", Handle: "@alice@example.test", CreatedAt: now}
	carol := &model.Account{ID: "carol", Username: "carol", Handle: "@carol@example.test", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	if err := st.CreateAccount(carol); err != nil {
		t.Fatalf("CreateAccount carol: %v", err)
	}
	bob := model.Author{ID: "bob", Handle: "@bob@example.test", LocalAccountID: "bob"}
	dave := model.Author{Protocol: model.ProtocolActivityPub, ID: "https://remote/users/dave", Handle: "@dave@remote.test", Instance: "remote.test"}
	st.AddFollow(&model.Follow{ID: "f1", Follower: bob, Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolKnotia, CreatedAt: now})
	st.AddFollow(&model.Follow{ID: "f2", Follower: dave, Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolKnotia, CreatedAt: now})

	if moved := st.RedirectFollowee(alice.ID, model.AuthorFromAccount(carol), now); moved != 2 {
		t.Fatalf("moved = %d, want 2", moved)
	}
	if len(st.ListFollowers(alice.ID)) != 0 {
		t.Errorf("alice followers after redirect = %d, want 0", len(st.ListFollowers(alice.ID)))
	}
	followers := st.ListFollowers(carol.ID)
	if len(followers) != 2 {
		t.Fatalf("carol followers = %d, want 2", len(followers))
	}
	if !st.IsFollowing("bob", carol.ID) || !st.IsFollowing(dave.ID, carol.ID) {
		t.Errorf("followers not redirected to carol: %+v", followers)
	}
	// Duplicate target edges collapse.
	st.AddFollow(&model.Follow{ID: "f3", Follower: bob, Followee: model.AuthorFromAccount(carol), Protocol: model.ProtocolKnotia, CreatedAt: now})
	// Add a fresh edge to alice then redirect; bob already follows carol, so it collapses.
	st.AddFollow(&model.Follow{ID: "f4", Follower: bob, Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolKnotia, CreatedAt: now})
	if moved := st.RedirectFollowee(alice.ID, model.AuthorFromAccount(carol), now); moved != 1 {
		t.Errorf("duplicate redirect moved = %d, want 1", moved)
	}
	if len(st.ListFollowing("bob")) != 1 {
		t.Errorf("bob following after dedupe = %+v", st.ListFollowing("bob"))
	}

	if _, err := st.AddAccountAlias(alice.ID, "https://example.test/users/alice"); err != nil {
		t.Fatalf("AddAccountAlias: %v", err)
	}
	if _, err := st.AddAccountAlias(alice.ID, "https://example.test/users/alice"); err != nil {
		t.Fatalf("AddAccountAlias duplicate: %v", err)
	}
	updated, err := st.SetAccountMoved(alice.ID, carol.ID, carol.Handle, "https://example.test/users/carol", now)
	if err != nil {
		t.Fatalf("SetAccountMoved: %v", err)
	}
	if updated.MovedToAccountID != carol.ID || updated.MovedToHandle != carol.Handle || updated.MovedAt == nil || len(updated.AlsoKnownAs) != 1 {
		t.Errorf("moved account = %+v", updated)
	}
}
