package migration_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/migration"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestMoveLocalAccountTransfersFollowersAndAlias(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	alice := &model.Account{ID: "alice", Username: "alice", Handle: "@alice@example.test", DisplayName: "Alice", CreatedAt: now}
	carol := &model.Account{ID: "carol", Username: "carol", Handle: "@carol@example.test", DisplayName: "Carol", CreatedAt: now}
	for _, a := range []*model.Account{alice, carol} {
		if err := st.CreateAccount(a); err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
	}
	bob := model.Author{ID: "bob", Handle: "@bob@example.test", LocalAccountID: "bob"}
	if _, created := st.AddFollow(&model.Follow{
		ID: "f1", Follower: bob, Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolKnotia, CreatedAt: now,
	}); !created {
		t.Fatalf("add follow failed")
	}
	reg := adapter.NewRegistry()
	resolver := interop.NewIdentityResolver(reg, "example.test")
	apubSvc := apub.NewService(st, "https://example.test", "example.test", clock, logger)
	svc := migration.NewService(st, nil, apubSvc, resolver, "example.test", clock, logger)

	result, err := svc.MoveAccount(context.Background(), alice, "carol")
	if err != nil {
		t.Fatalf("MoveAccount: %v", err)
	}
	if result.TargetHandle != carol.Handle || result.FollowersMoved != 1 {
		t.Errorf("result = %+v", result)
	}
	if !st.IsFollowing("bob", carol.ID) || st.IsFollowing("bob", alice.ID) {
		t.Errorf("bob follows = %+v", st.ListFollowing("bob"))
	}
	updated, err := st.GetAccount(alice.ID)
	if err != nil || updated.MovedToAccountID != carol.ID || updated.MovedAt == nil {
		t.Errorf("alice after move = %+v err=%v", updated, err)
	}
	oldActor := apubSvc.ActorURL(alice)
	target, err := st.GetAccount(carol.ID)
	if err != nil {
		t.Fatalf("GetAccount carol: %v", err)
	}
	if len(target.AlsoKnownAs) != 1 || target.AlsoKnownAs[0] != oldActor {
		t.Errorf("carol aliases = %v, want [%s]", target.AlsoKnownAs, oldActor)
	}
	if result.Account.MovedToActorURL != apubSvc.ActorURL(carol) {
		t.Errorf("movedToActorURL = %q, want %q", result.Account.MovedToActorURL, apubSvc.ActorURL(carol))
	}
	// Moving an already moved account is a conflict.
	if _, err := svc.MoveAccount(context.Background(), updated, "carol"); err == nil {
		t.Errorf("second move should fail")
	}
}
