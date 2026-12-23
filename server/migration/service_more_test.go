package migration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/migration"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestMoveLocalAccountTransfersMediaAndDMs(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	alice := &model.Account{ID: "alice", Username: "alice", Handle: "@alice@example.test", DisplayName: "Alice", CreatedAt: now}
	carol := &model.Account{ID: "carol", Username: "carol", Handle: "@carol@example.test", DisplayName: "Carol", CreatedAt: now}
	bob := &model.Account{ID: "bob", Username: "bob", Handle: "@bob@example.test", DisplayName: "Bob", CreatedAt: now}
	for _, a := range []*model.Account{alice, carol, bob} {
		if err := st.CreateAccount(a); err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
	}
	for _, id := range []string{"m1", "m2"} {
		if err := st.AddMedia(&model.Media{ID: id, AccountID: alice.ID, ContentType: "image/png", Size: 10, CreatedAt: now}); err != nil {
			t.Fatalf("AddMedia: %v", err)
		}
	}
	conv := &model.Conversation{ID: "dm1", Kind: model.ConversationKindDirect, ParticipantIDs: []string{alice.ID, bob.ID}, CreatedBy: alice.ID, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateConversation(conv); err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := st.AddDirectMessage(&model.DirectMessage{
		ID: "msg1", ConversationID: conv.ID, SenderID: alice.ID, Sender: model.AuthorFromAccount(alice),
		Content: "hello from alice", CreatedAt: now,
	}); err != nil {
		t.Fatalf("AddDirectMessage: %v", err)
	}

	reg := adapter.NewRegistry()
	resolver := interop.NewIdentityResolver(reg, "example.test")
	apubSvc := apub.NewService(st, "https://example.test", "example.test", clock, logger)
	svc := migration.NewService(st, nil, apubSvc, resolver, "example.test", clock, logger)
	result, err := svc.MoveAccount(context.Background(), alice, "carol")
	if err != nil {
		t.Fatalf("MoveAccount: %v", err)
	}
	if result.MediaMoved != 2 || result.DMConversationsMoved != 1 || result.DMMessagesMoved != 1 {
		t.Errorf("transfer counts = media %d dm conv %d dm msg %d", result.MediaMoved, result.DMConversationsMoved, result.DMMessagesMoved)
	}
	if len(st.ListMedia("carol")) != 2 || len(st.ListMedia("alice")) != 0 {
		t.Errorf("media ownership was not transferred")
	}
	convs := st.ListConversations("carol")
	if len(convs) != 1 || len(st.ListConversations("alice")) != 0 {
		t.Fatalf("carol conversations = %+v, alice = %+v", convs, st.ListConversations("alice"))
	}
	msgs := st.ListDirectMessages(convs[0].ID, 10, "")
	if len(msgs) != 1 || msgs[0].SenderID != "carol" || msgs[0].Content != "hello from alice" {
		t.Errorf("transferred messages = %+v", msgs)
	}
}

type fakeAPProfileAdapter struct {
	profile *adapter.RemoteProfile
}

func (f *fakeAPProfileAdapter) Protocol() model.Protocol { return model.ProtocolActivityPub }
func (f *fakeAPProfileAdapter) Capabilities(context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{Protocol: model.ProtocolActivityPub}, nil
}
func (f *fakeAPProfileAdapter) FetchProfile(context.Context, string) (*adapter.RemoteProfile, error) {
	cp := *f.profile
	return &cp, nil
}
func (f *fakeAPProfileAdapter) FetchPost(context.Context, string) (*adapter.RemotePost, error) {
	return nil, adapter.ErrNotFound
}
func (f *fakeAPProfileAdapter) Publish(context.Context, adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}
func (f *fakeAPProfileAdapter) Follow(context.Context, adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}
func (f *fakeAPProfileAdapter) Like(context.Context, adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}
func (f *fakeAPProfileAdapter) React(context.Context, adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}
func (f *fakeAPProfileAdapter) Repost(context.Context, adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}
func (f *fakeAPProfileAdapter) Delete(context.Context, adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, adapter.ErrNotImplemented
}

func runRemoteAPMove(t *testing.T, withAlias bool) (*model.Account, *store.Memory, error) {
	t.Helper()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	alice := &model.Account{ID: "alice", Username: "alice", Handle: "@alice@example.test", DisplayName: "Alice", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/activity+json")
		actor := map[string]any{
			"@context": "https://www.w3.org/ns/activitystreams",
			"id":       server.URL + "/users/new",
			"type":     "Person",
			"inbox":    server.URL + "/users/new/inbox",
		}
		if withAlias {
			actor["alsoKnownAs"] = []string{"https://example.test/users/alice"}
		}
		_ = json.NewEncoder(w).Encode(actor)
	}))
	t.Cleanup(server.Close)
	actorURL := server.URL + "/users/new"
	fake := &fakeAPProfileAdapter{profile: &adapter.RemoteProfile{
		Protocol: model.ProtocolActivityPub, ID: actorURL, Handle: "@new@remote.test",
		Instance: "remote.test",
	}}
	reg := adapter.NewRegistry(fake)
	resolver := interop.NewIdentityResolver(reg, "example.test")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	apubSvc := apub.NewService(st, "https://example.test", "example.test", clock, logger)
	svc := migration.NewService(st, nil, apubSvc, resolver, "example.test", clock, logger)
	_, err := svc.MoveAccount(context.Background(), alice, "activitypub:"+actorURL)
	updated, _ := st.GetAccount(alice.ID)
	return updated, st, err
}

func TestMoveRemoteActivityPubRequiresAlsoKnownAs(t *testing.T) {
	updated, _, err := runRemoteAPMove(t, false)
	if err == nil {
		t.Fatalf("MoveAccount without alsoKnownAs should fail")
	}
	if !errors.Is(err, interop.ErrInvalidInput) || !strings.Contains(err.Error(), "alsoKnownAs") {
		t.Errorf("err = %v, want invalid_input mentioning alsoKnownAs", err)
	}
	if updated.MovedAt != nil {
		t.Errorf("account should not be marked moved on failed validation")
	}
	updated, st, err := runRemoteAPMove(t, true)
	if err != nil {
		t.Fatalf("MoveAccount with alsoKnownAs: %v", err)
	}
	if updated.MovedAt == nil || !strings.Contains(updated.MovedToActorURL, "/users/new") {
		t.Errorf("moved account = %+v", updated)
	}
	_ = fmt.Sprintf("%+v", st)
}
