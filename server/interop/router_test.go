package interop_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// fakeAdapter is an in-memory adapter used to test routing without network.
type fakeAdapter struct {
	protocol model.Protocol
	caps     adapter.CapabilitySet

	mu        sync.Mutex
	published []adapter.PublishRequest
	likes     []adapter.LikeRequest
	reactions []adapter.ReactRequest
	reposts   []adapter.RepostRequest
	follows   []adapter.FollowRequest
	deletes   []adapter.DeleteRequest
	profiles  map[string]*adapter.RemoteProfile
}

func newFake(protocol model.Protocol, visibilities []model.Visibility, supports map[adapter.Capability]adapter.SupportLevel) *fakeAdapter {
	return &fakeAdapter{
		protocol: protocol,
		caps: adapter.CapabilitySet{
			Protocol:     protocol,
			DisplayName:  protocol.DisplayName(),
			Supports:     supports,
			Visibilities: visibilities,
		},
		profiles: make(map[string]*adapter.RemoteProfile),
	}
}

func (f *fakeAdapter) Protocol() model.Protocol { return f.protocol }

func (f *fakeAdapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return f.caps, nil
}

func (f *fakeAdapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p, ok := f.profiles[identifier]; ok {
		return p, nil
	}
	return nil, adapter.ErrNotFound
}

func (f *fakeAdapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	return nil, adapter.ErrNotFound
}

func (f *fakeAdapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.published = append(f.published, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:" + req.IdempotencyKey, Delivered: true}, nil
}

func (f *fakeAdapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.follows = append(f.follows, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:follow", Delivered: true}, nil
}

func (f *fakeAdapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.likes = append(f.likes, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:like", Delivered: true}, nil
}

func (f *fakeAdapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reactions = append(f.reactions, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:react", Delivered: true}, nil
}

func (f *fakeAdapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reposts = append(f.reposts, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:repost", Delivered: true}, nil
}

func (f *fakeAdapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, req)
	return &adapter.DeliveryResult{Protocol: f.protocol, ObjectID: "ext:delete", Delivered: true}, nil
}

func (f *fakeAdapter) countPublished() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.published)
}

func (f *fakeAdapter) countLikes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.likes)
}

func (f *fakeAdapter) countReactions() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reactions)
}

type testEnv struct {
	store    *store.Memory
	registry *adapter.Registry
	caps     *interop.CapabilityManager
	router   *interop.Router
	mapper   *interop.ObjectMapper
	now      time.Time
}

func newTestEnv(t *testing.T, adapters ...adapter.Adapter) *testEnv {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry(adapters...)
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	return &testEnv{store: st, registry: reg, caps: caps, router: router, mapper: mapper, now: now}
}

func fullSupports() map[adapter.Capability]adapter.SupportLevel {
	m := make(map[adapter.Capability]adapter.SupportLevel, len(adapter.AllCapabilities))
	for _, c := range adapter.AllCapabilities {
		m[c] = adapter.SupportFull
	}
	return m
}

func (e *testEnv) createAccount(t *testing.T, username string) *model.Account {
	t.Helper()
	a := &model.Account{
		ID:          model.NewID("user"),
		Username:    username,
		Handle:      "@" + username + "@social.example",
		DisplayName: strings.ToUpper(username[:1]) + username[1:],
		CreatedAt:   e.now,
	}
	if err := e.store.CreateAccount(a); err != nil {
		t.Fatalf("create account: %v", err)
	}
	return a
}

func (e *testEnv) linkIdentity(t *testing.T, accountID string, protocol model.Protocol, identifier string, verified bool) {
	t.Helper()
	li := &model.LinkedIdentity{
		ID:         model.NewID("identity"),
		AccountID:  accountID,
		Protocol:   protocol,
		Identifier: identifier,
		Verified:   verified,
		CreatedAt:  e.now,
	}
	if err := e.store.AddIdentity(li); err != nil {
		t.Fatalf("add identity: %v", err)
	}
}

func (e *testEnv) addRemotePost(t *testing.T, rp *adapter.RemotePost) model.Post {
	t.Helper()
	post := e.mapper.PostFromRemote(rp)
	if err := e.store.CreatePost(&post); err != nil {
		t.Fatalf("create remote post: %v", err)
	}
	return post
}

func TestCreatePostFanOutAndPrivacyRefusal(t *testing.T) {
	ap := newFake(model.ProtocolActivityPub,
		[]model.Visibility{model.VisibilityPublic, model.VisibilityUnlisted, model.VisibilityFollowers, model.VisibilityMentioned},
		fullSupports())
	nostr := newFake(model.ProtocolNostr,
		[]model.Visibility{model.VisibilityPublic},
		fullSupports())
	env := newTestEnv(t, ap, nostr)
	acc := env.createAccount(t, "suiren")
	env.linkIdentity(t, acc.ID, model.ProtocolActivityPub, "@suiren@mastodon.social", true)
	env.linkIdentity(t, acc.ID, model.ProtocolNostr, "npub1suiren", true)

	// Followers-only post: ActivityPub can represent it, Nostr cannot.
	res, err := env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content:    "followers only",
		Visibility: model.VisibilityFollowers,
	})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if len(res.Deliveries) != 2 {
		t.Fatalf("expected 2 deliveries, got %d", len(res.Deliveries))
	}
	byProtocol := map[model.Protocol]model.Delivery{}
	for _, d := range res.Deliveries {
		byProtocol[d.Protocol] = d
	}
	if d := byProtocol[model.ProtocolActivityPub]; d.Status != model.DeliveryDelivered {
		t.Errorf("activitypub delivery = %q, want delivered (%s)", d.Status, d.Reason)
	}
	if d := byProtocol[model.ProtocolNostr]; d.Status != model.DeliveryRefused || !strings.Contains(d.Reason, "privacy") {
		t.Errorf("nostr delivery = %q (%s), want refused with privacy reason", d.Status, d.Reason)
	}
	if ap.countPublished() != 1 || nostr.countPublished() != 0 {
		t.Errorf("publish calls: ap=%d nostr=%d, want 1/0", ap.countPublished(), nostr.countPublished())
	}

	// Public post: both protocols receive it.
	res, err = env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content:    "hello social web",
		Visibility: model.VisibilityPublic,
	})
	if err != nil {
		t.Fatalf("CreatePost public: %v", err)
	}
	if ap.countPublished() != 2 || nostr.countPublished() != 1 {
		t.Errorf("publish calls after public post: ap=%d nostr=%d, want 2/1", ap.countPublished(), nostr.countPublished())
	}
	for _, d := range res.Deliveries {
		if d.Status != model.DeliveryDelivered {
			t.Errorf("%s delivery = %q, want delivered: %s", d.Protocol, d.Status, d.Reason)
		}
	}
}

func TestUnverifiedIdentityIsNotUsedForFanOut(t *testing.T) {
	ap := newFake(model.ProtocolActivityPub, []model.Visibility{model.VisibilityPublic}, fullSupports())
	env := newTestEnv(t, ap)
	acc := env.createAccount(t, "suiren")
	env.linkIdentity(t, acc.ID, model.ProtocolActivityPub, "@suiren@mastodon.social", false)

	res, err := env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{Content: "hi"})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if len(res.Deliveries) != 0 || ap.countPublished() != 0 {
		t.Errorf("unverified linked identity must not be used for fan-out")
	}
}

func TestReplyClampsVisibilityAndNotifies(t *testing.T) {
	env := newTestEnv(t)
	alice := env.createAccount(t, "alice")
	bob := env.createAccount(t, "bob")

	parent, err := env.router.CreatePost(context.Background(), alice.ID, interop.PublishInput{
		Content:    "close friends only",
		Visibility: model.VisibilityFollowers,
	})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}

	// Bob requests a public reply, which would widen the audience: clamp.
	reply, err := env.router.Reply(context.Background(), bob.ID, parent.Post.ID, "public reply?", "public")
	if err != nil {
		t.Fatalf("Reply: %v", err)
	}
	if reply.Post.Visibility != model.VisibilityFollowers {
		t.Errorf("reply visibility = %q, want followers (clamped)", reply.Post.Visibility)
	}
	if reply.Post.InReplyTo != parent.Post.ID {
		t.Errorf("reply in_reply_to = %q, want %q", reply.Post.InReplyTo, parent.Post.ID)
	}

	// A narrower reply stays narrow.
	privateReply, err := env.router.Reply(context.Background(), bob.ID, parent.Post.ID, "secret", "private")
	if err != nil {
		t.Fatalf("Reply private: %v", err)
	}
	if privateReply.Post.Visibility != model.VisibilityPrivate {
		t.Errorf("reply visibility = %q, want private", privateReply.Post.Visibility)
	}

	notifs := env.store.ListNotifications(alice.ID)
	if len(notifs) != 2 {
		t.Fatalf("expected 2 notifications, got %d", len(notifs))
	}
	for _, n := range notifs {
		if n.Type != model.NotificationReply {
			t.Errorf("notification type = %q, want reply", n.Type)
		}
	}
}

func TestCrossProtocolReply(t *testing.T) {
	ap := newFake(model.ProtocolActivityPub,
		[]model.Visibility{model.VisibilityPublic, model.VisibilityFollowers}, fullSupports())
	nostr := newFake(model.ProtocolNostr,
		[]model.Visibility{model.VisibilityPublic}, fullSupports())
	env := newTestEnv(t, ap, nostr)
	acc := env.createAccount(t, "suiren")

	apPost := env.addRemotePost(t, &adapter.RemotePost{
		Protocol:   model.ProtocolActivityPub,
		ObjectID:   "https://mastodon.social/users/alice/statuses/1",
		Author:     adapter.RemoteProfile{Protocol: model.ProtocolActivityPub, ID: "https://mastodon.social/users/alice", Handle: "@alice@mastodon.social", Instance: "mastodon.social"},
		Content:    "今日はいい天気！",
		Visibility: model.VisibilityPublic,
		CreatedAt:  env.now.Add(-time.Hour),
	})

	res, err := env.router.Reply(context.Background(), acc.ID, apPost.ID, "本当にいい天気だね！", "public")
	if err != nil {
		t.Fatalf("Reply to remote: %v", err)
	}
	if ap.countPublished() != 1 {
		t.Fatalf("activitypub publish calls = %d, want 1", ap.countPublished())
	}
	req := ap.published[0]
	if req.InReplyTo == nil || req.InReplyTo.Identifier != "https://mastodon.social/users/alice/statuses/1" {
		t.Errorf("InReplyTo = %+v, want source object ID", req.InReplyTo)
	}
	if res.Post.InReplyTo != apPost.ID {
		t.Errorf("local reply in_reply_to = %q, want %q", res.Post.InReplyTo, apPost.ID)
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Status != model.DeliveryDelivered {
		t.Errorf("deliveries = %+v, want one delivered", res.Deliveries)
	}

	// Privacy refusal: followers-only reply to a Nostr post (Nostr supports public only).
	nostrPost := env.addRemotePost(t, &adapter.RemotePost{
		Protocol:   model.ProtocolNostr,
		ObjectID:   "eventid-nostr-1",
		Author:     adapter.RemoteProfile{Protocol: model.ProtocolNostr, ID: "npub1bob", Instance: "relay.example"},
		Content:    "nostr note",
		Visibility: model.VisibilityPublic,
		CreatedAt:  env.now.Add(-time.Hour),
	})
	_, err = env.router.Reply(context.Background(), acc.ID, nostrPost.ID, "followers only reply", "followers")
	if !errors.Is(err, interop.ErrPrivacy) {
		t.Fatalf("err = %v, want ErrPrivacy", err)
	}
	if nostr.countPublished() != 0 {
		t.Errorf("nostr publish must not be called for refused visibility")
	}
}

func TestEmojiReactionFallsBackToLike(t *testing.T) {
	supports := fullSupports()
	supports[adapter.CapEmojiReaction] = adapter.SupportUnsupported
	ap := newFake(model.ProtocolActivityPub, []model.Visibility{model.VisibilityPublic}, supports)
	env := newTestEnv(t, ap)
	acc := env.createAccount(t, "suiren")
	remote := env.addRemotePost(t, &adapter.RemotePost{
		Protocol:   model.ProtocolActivityPub,
		ObjectID:   "https://mastodon.social/users/alice/statuses/2",
		Author:     adapter.RemoteProfile{Protocol: model.ProtocolActivityPub, ID: "https://mastodon.social/users/alice"},
		Content:    "hello",
		Visibility: model.VisibilityPublic,
		CreatedAt:  env.now,
	})

	res, err := env.router.React(context.Background(), acc.ID, remote.ID, "🔥")
	if err != nil {
		t.Fatalf("React: %v", err)
	}
	if ap.countReactions() != 0 || ap.countLikes() != 1 {
		t.Errorf("adapter calls: react=%d like=%d, want 0/1", ap.countReactions(), ap.countLikes())
	}
	if res.Reaction.Kind != model.ReactionKindLike {
		t.Errorf("reaction kind = %q, want like (lossy fallback)", res.Reaction.Kind)
	}
	if !res.Reaction.Lossy || res.Reaction.Emoji != "🔥" {
		t.Errorf("reaction = %+v, want lossy with emoji preserved", res.Reaction)
	}
	if res.Reaction.OriginalKind != "emoji:🔥" {
		t.Errorf("original_kind = %q, want emoji:🔥", res.Reaction.OriginalKind)
	}
	if res.Delivery == nil || !res.Delivery.Lossy || res.Delivery.Status != model.DeliveryDelivered {
		t.Errorf("delivery = %+v, want delivered+lossy", res.Delivery)
	}

	// When the protocol supports emoji reactions they are sent natively.
	supports2 := fullSupports()
	ap2 := newFake(model.ProtocolActivityPub, []model.Visibility{model.VisibilityPublic}, supports2)
	env2 := newTestEnv(t, ap2)
	acc2 := env2.createAccount(t, "suiren")
	remote2 := env2.addRemotePost(t, &adapter.RemotePost{
		Protocol:   model.ProtocolActivityPub,
		ObjectID:   "https://mastodon.social/users/alice/statuses/3",
		Author:     adapter.RemoteProfile{Protocol: model.ProtocolActivityPub, ID: "https://mastodon.social/users/alice"},
		Content:    "hello",
		Visibility: model.VisibilityPublic,
		CreatedAt:  env2.now,
	})
	res2, err := env2.router.React(context.Background(), acc2.ID, remote2.ID, "🎉")
	if err != nil {
		t.Fatalf("React native: %v", err)
	}
	if ap2.countReactions() != 1 || ap2.countLikes() != 0 {
		t.Errorf("adapter calls: react=%d like=%d, want 1/0", ap2.countReactions(), ap2.countLikes())
	}
	if res2.Reaction.Kind != model.ReactionKindEmoji || res2.Reaction.Lossy {
		t.Errorf("reaction = %+v, want emoji not lossy", res2.Reaction)
	}
}

func TestEmojiReactionRefusedWhenNoFallback(t *testing.T) {
	supports := fullSupports()
	supports[adapter.CapEmojiReaction] = adapter.SupportUnsupported
	supports[adapter.CapLike] = adapter.SupportUnsupported
	ap := newFake(model.ProtocolActivityPub, []model.Visibility{model.VisibilityPublic}, supports)
	env := newTestEnv(t, ap)
	acc := env.createAccount(t, "suiren")
	remote := env.addRemotePost(t, &adapter.RemotePost{
		Protocol:   model.ProtocolActivityPub,
		ObjectID:   "https://mastodon.social/users/alice/statuses/4",
		Author:     adapter.RemoteProfile{Protocol: model.ProtocolActivityPub, ID: "https://mastodon.social/users/alice"},
		Content:    "hello",
		Visibility: model.VisibilityPublic,
		CreatedAt:  env.now,
	})
	_, err := env.router.React(context.Background(), acc.ID, remote.ID, "🔥")
	if !errors.Is(err, interop.ErrCapability) {
		t.Fatalf("err = %v, want ErrCapability", err)
	}
	if ap.countReactions() != 0 || ap.countLikes() != 0 {
		t.Errorf("no adapter write calls expected")
	}
}

func TestLikeAndRepostOnLocalPost(t *testing.T) {
	env := newTestEnv(t)
	alice := env.createAccount(t, "alice")
	bob := env.createAccount(t, "bob")
	p, err := env.router.CreatePost(context.Background(), alice.ID, interop.PublishInput{Content: "hello"})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if _, err := env.router.Like(context.Background(), bob.ID, p.Post.ID); err != nil {
		t.Fatalf("Like: %v", err)
	}
	if _, err := env.router.React(context.Background(), bob.ID, p.Post.ID, "👍"); err != nil {
		t.Fatalf("React: %v", err)
	}
	if _, err := env.router.Repost(context.Background(), bob.ID, p.Post.ID); err != nil {
		t.Fatalf("Repost: %v", err)
	}
	// Duplicate like is deduplicated.
	if _, err := env.router.Like(context.Background(), bob.ID, p.Post.ID); err != nil {
		t.Fatalf("Like duplicate: %v", err)
	}
	summary := env.store.SummarizeReactions(p.Post.ID)
	if summary.Likes != 1 || summary.Reposts != 1 || summary.Emojis["👍"] != 1 {
		t.Errorf("summary = %+v", summary)
	}
	if notifs := env.store.ListNotifications(alice.ID); len(notifs) != 3 {
		t.Errorf("notifications = %d, want 3", len(notifs))
	}
}

func TestFollowLocalAndRemote(t *testing.T) {
	ap := newFake(model.ProtocolActivityPub, []model.Visibility{model.VisibilityPublic}, fullSupports())
	ap.profiles["@alice@mastodon.social"] = &adapter.RemoteProfile{
		Protocol:    model.ProtocolActivityPub,
		ID:          "https://mastodon.social/users/alice",
		Handle:      "@alice@mastodon.social",
		DisplayName: "Alice",
		Instance:    "mastodon.social",
	}
	env := newTestEnv(t, ap)
	alice := env.createAccount(t, "alice")
	bob := env.createAccount(t, "bob")

	// Local follow by handle.
	res, err := env.router.Follow(context.Background(), bob.ID, "@alice@social.example")
	if err != nil {
		t.Fatalf("Follow local: %v", err)
	}
	if res.Follow.Protocol != model.ProtocolKnotia || res.Follow.Followee.ID != alice.ID {
		t.Errorf("follow = %+v", res.Follow)
	}
	if notifs := env.store.ListNotifications(alice.ID); len(notifs) != 1 || notifs[0].Type != model.NotificationFollow {
		t.Errorf("notifications = %+v, want follow", notifs)
	}

	// Self-follow is rejected.
	if _, err := env.router.Follow(context.Background(), bob.ID, "@bob@social.example"); !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("self follow err = %v, want ErrInvalidInput", err)
	}

	// Remote follow.
	res, err = env.router.Follow(context.Background(), bob.ID, "@alice@mastodon.social")
	if err != nil {
		t.Fatalf("Follow remote: %v", err)
	}
	if res.Follow.Protocol != model.ProtocolActivityPub || res.Follow.Followee.ID != "https://mastodon.social/users/alice" {
		t.Errorf("remote follow = %+v", res.Follow)
	}
	if len(ap.follows) != 1 || ap.follows[0].Target.Identifier != "https://mastodon.social/users/alice" {
		t.Errorf("adapter follows = %+v", ap.follows)
	}
	if res.Delivery == nil || res.Delivery.Status != model.DeliveryDelivered {
		t.Errorf("delivery = %+v, want delivered", res.Delivery)
	}
}

func TestDeletePostOwnership(t *testing.T) {
	env := newTestEnv(t)
	alice := env.createAccount(t, "alice")
	bob := env.createAccount(t, "bob")
	p, err := env.router.CreatePost(context.Background(), alice.ID, interop.PublishInput{Content: "to delete"})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if err := env.router.DeletePost(context.Background(), bob.ID, p.Post.ID); !errors.Is(err, interop.ErrForbidden) {
		t.Errorf("delete by other err = %v, want ErrForbidden", err)
	}
	if err := env.router.DeletePost(context.Background(), alice.ID, p.Post.ID); err != nil {
		t.Fatalf("DeletePost: %v", err)
	}
	if got := env.store.ListTimeline(10, ""); len(got) != 0 {
		t.Errorf("timeline after delete = %d posts, want 0", len(got))
	}
}

func TestCapabilityManager(t *testing.T) {
	nostr := newFake(model.ProtocolNostr, []model.Visibility{model.VisibilityPublic}, fullSupports())
	env := newTestEnv(t, nostr)
	ctx := context.Background()

	if err := env.caps.Require(ctx, model.ProtocolNostr, adapter.CapPublish, model.VisibilityFollowers); !errors.Is(err, interop.ErrPrivacy) {
		t.Errorf("Require followers on nostr err = %v, want ErrPrivacy", err)
	}
	if err := env.caps.Require(ctx, model.ProtocolNostr, adapter.CapPublish, model.VisibilityPublic); err != nil {
		t.Errorf("Require public on nostr: %v", err)
	}
	if err := env.caps.Require(ctx, model.ProtocolKnotia, adapter.CapPublish, model.VisibilityPrivate); err != nil {
		t.Errorf("Require private on native: %v", err)
	}
	if err := env.caps.Require(ctx, model.ProtocolATProto, adapter.CapLike, ""); !errors.Is(err, interop.ErrCapability) {
		t.Errorf("Require on unregistered protocol err = %v, want ErrCapability", err)
	}

	matrix, err := env.caps.Matrix(ctx)
	if err != nil {
		t.Fatalf("Matrix: %v", err)
	}
	if len(matrix) != 2 || matrix[0].Protocol != model.ProtocolKnotia || matrix[1].Protocol != model.ProtocolNostr {
		t.Errorf("matrix order = %+v", matrix)
	}
	if matrix[1].Level(adapter.CapPoll) != adapter.SupportFull {
		t.Errorf("explicit capability missing in matrix")
	}
}

func TestIdentityResolverParse(t *testing.T) {
	env := newTestEnv(t)
	cases := []struct {
		in       string
		wantErr  bool
		protocol model.Protocol
		ident    string
		instance string
	}{
		{in: "@alice@mastodon.social", protocol: model.ProtocolActivityPub, ident: "@alice@mastodon.social", instance: "mastodon.social"},
		{in: "acct:alice@mastodon.social", protocol: model.ProtocolActivityPub, ident: "@alice@mastodon.social", instance: "mastodon.social"},
		{in: "@suiren@social.example", protocol: model.ProtocolKnotia, ident: "@suiren@social.example", instance: "social.example"},
		{in: "https://mastodon.social/users/alice", protocol: model.ProtocolActivityPub, ident: "https://mastodon.social/users/alice", instance: "mastodon.social"},
		{in: "npub1qpzry9x8gf2tvdw0s3jn54khce6mua7lc4e6v", protocol: model.ProtocolNostr, ident: "npub1qpzry9x8gf2tvdw0s3jn54khce6mua7lc4e6v"},
		{in: "did:plc:abc123", protocol: model.ProtocolATProto, ident: "did:plc:abc123"},
		{in: "atproto:suiren.bsky.social", protocol: model.ProtocolATProto, ident: "suiren.bsky.social"},
		{in: "urn:knotia:user:abc", protocol: model.ProtocolKnotia, ident: "urn:knotia:user:abc"},
		{in: "suiren.bsky.social", wantErr: true},
		{in: "", wantErr: true},
		{in: "not a handle", wantErr: true},
	}
	resolver := interop.NewIdentityResolver(env.registry, "social.example")
	for _, tc := range cases {
		got, err := resolver.Parse(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Parse(%q) expected error, got %+v", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.in, err)
			continue
		}
		if got.Protocol != tc.protocol || got.Identifier != tc.ident || got.Instance != tc.instance {
			t.Errorf("Parse(%q) = %+v, want protocol=%s ident=%s instance=%s", tc.in, got, tc.protocol, tc.ident, tc.instance)
		}
	}
}
