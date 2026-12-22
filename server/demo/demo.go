// Package demo seeds a store with simulated federation data so the API and
// web client can be demonstrated without live remote servers.
package demo

import (
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// DemoAccount and DemoPassword are the demo login credentials when -demo is used.
const (
	DemoAccount  = "suiren"
	DemoPassword = "knotia-demo"
)

// Seed populates st with one native account, its linked identities, and cached
// posts from simulated ActivityPub, Nostr and AT Protocol actors. It is a
// no-op when an account with the demo handle already exists (persisted state).
func Seed(st *store.Memory, mapper *interop.ObjectMapper, domain string, now time.Time) error {
	if _, err := st.GetAccountByHandle("@suiren@" + domain); err == nil {
		return nil
	}
	suiren := &model.Account{
		Role:        model.RoleAdmin,
		ID:          model.NewID("user"),
		Username:    "suiren",
		Handle:      "@suiren@" + domain,
		DisplayName: "Suiren",
		Bio:         "KNOTIA 開発中。One Platform. Every Protocol.",
		CreatedAt:   now.Add(-72 * time.Hour),
	}
	if err := st.CreateAccount(suiren); err != nil {
		return err
	}
	hash, err := auth.HashPassword(DemoPassword)
	if err != nil {
		return err
	}
	if err := st.SetPassword(suiren.ID, hash); err != nil {
		return err
	}

	verifiedAP := now.Add(-48 * time.Hour)
	verifiedNostr := now.Add(-36 * time.Hour)
	verifiedAT := now.Add(-24 * time.Hour)
	identities := []model.LinkedIdentity{
		{
			ID:            model.NewID("identity"),
			AccountID:     suiren.ID,
			Protocol:      model.ProtocolActivityPub,
			Identifier:    "@suiren@mastodon.social",
			DisplayHandle: "@suiren@mastodon.social",
			Instance:      "mastodon.social",
			Proof:         model.Proof{Method: "http-get", Challenge: "demo-challenge"},
			Verified:      true,
			CreatedAt:     verifiedAP,
			VerifiedAt:    &verifiedAP,
		},
		{
			ID:            model.NewID("identity"),
			AccountID:     suiren.ID,
			Protocol:      model.ProtocolNostr,
			Identifier:    "npub1qpzry9x8gf2tvdw0s3jn54khce6mua7lc4e6v",
			DisplayHandle: "npub1qpzr…c4e6v",
			Instance:      "relay.example",
			Proof:         model.Proof{Method: "nostr-signature", Challenge: "demo-challenge"},
			Verified:      true,
			CreatedAt:     verifiedNostr,
			VerifiedAt:    &verifiedNostr,
		},
		{
			ID:            model.NewID("identity"),
			AccountID:     suiren.ID,
			Protocol:      model.ProtocolATProto,
			Identifier:    "did:plc:suirenknotiademo00000000",
			DisplayHandle: "suiren.bsky.social",
			Instance:      "bsky.app",
			Proof:         model.Proof{Method: "atproto-did"},
			Verified:      true,
			CreatedAt:     verifiedAT,
			VerifiedAt:    &verifiedAT,
		},
	}
	for i := range identities {
		if err := st.AddIdentity(&identities[i]); err != nil {
			return err
		}
	}

	// Simulated remote posts (cached with provenance).
	alice := adapter.RemoteProfile{
		Protocol:    model.ProtocolActivityPub,
		ID:          "https://mastodon.social/users/alice",
		Handle:      "@alice@mastodon.social",
		DisplayName: "Alice",
		Instance:    "mastodon.social",
	}
	aliceObjectID := "https://mastodon.social/users/alice/statuses/1001"
	alicePost := mapper.PostFromRemote(&adapter.RemotePost{
		Protocol:           model.ProtocolActivityPub,
		ObjectID:           aliceObjectID,
		Author:             alice,
		Content:            "今日はいい天気！",
		Visibility:         model.VisibilityPublic,
		CreatedAt:          now.Add(-2 * time.Hour),
		SignatureReference: "http-signature",
	})
	alicePost.CreatedAt = now.Add(-2 * time.Hour)
	alicePost.Source.OriginalTimestamp = now.Add(-2 * time.Hour)
	if err := st.CreatePost(&alicePost); err != nil {
		return err
	}

	bob := adapter.RemoteProfile{
		Protocol:    model.ProtocolNostr,
		ID:          "npub1bobknotiademo000000000000000000000000000000000000000000",
		Handle:      "npub1bob…demo",
		DisplayName: "Bob",
		Instance:    "relay.example",
	}
	bobPost := mapper.PostFromRemote(&adapter.RemotePost{
		Protocol:           model.ProtocolNostr,
		ObjectID:           "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		Author:             bob,
		Content:            "本当にいい天気だね！",
		Visibility:         model.VisibilityPublic,
		CreatedAt:          now.Add(-45 * time.Minute),
		InReplyTo:          aliceObjectID,
		SignatureReference: "schnorr-sig",
	})
	bobPost.CreatedAt = now.Add(-45 * time.Minute)
	bobPost.Source.OriginalTimestamp = now.Add(-45 * time.Minute)
	if err := st.CreatePost(&bobPost); err != nil {
		return err
	}

	carol := adapter.RemoteProfile{
		Protocol:    model.ProtocolATProto,
		ID:          "did:plc:carolknotiademo00000000",
		Handle:      "carol.bsky.social",
		DisplayName: "Carol",
		Instance:    "bsky.app",
	}
	carolPost := mapper.PostFromRemote(&adapter.RemotePost{
		Protocol:           model.ProtocolATProto,
		ObjectID:           "at://did:plc:carolknotiademo00000000/app.bsky.feed.post/3knotia1",
		Author:             carol,
		Content:            "Bluesky からこんにちは！KNOTIA のタイムラインに届いてる？",
		Visibility:         model.VisibilityPublic,
		CreatedAt:          now.Add(-15 * time.Minute),
		SignatureReference: "bafyreidemo",
	})
	carolPost.CreatedAt = now.Add(-15 * time.Minute)
	carolPost.Source.OriginalTimestamp = now.Add(-15 * time.Minute)
	if err := st.CreatePost(&carolPost); err != nil {
		return err
	}

	// A native post from the local demo account.
	localID := model.NewID("post")
	created := now.Add(-5 * time.Minute)
	localPost := model.Post{
		ID:         localID,
		Author:     model.AuthorFromAccount(suiren),
		Content:    "KNOTIA へようこそ。One Platform. Every Protocol.",
		Visibility: model.VisibilityPublic,
		CreatedAt:  created,
		Tags:       []model.Tag{{Type: "hashtag", Name: "#KNOTIA"}},
		Source: model.Source{
			Protocol:          model.ProtocolKnotia,
			CanonicalObjectID: localID,
			SourceObjectID:    localID,
			SourceAuthorID:    suiren.ID,
			SourceInstance:    domain,
			OriginalTimestamp: created,
			ReceivedTimestamp: created,
		},
	}
	if err := st.CreatePost(&localPost); err != nil {
		return err
	}

	suirenAuthor := model.AuthorFromAccount(suiren)
	reactions := []model.Reaction{
		{
			ID:           model.NewID("reaction"),
			PostID:       alicePost.ID,
			Actor:        suirenAuthor,
			Kind:         model.ReactionKindLike,
			OriginalKind: model.ReactionKindLike,
			Protocol:     model.ProtocolActivityPub,
			CreatedAt:    now.Add(-90 * time.Minute),
		},
		{
			ID:           model.NewID("reaction"),
			PostID:       carolPost.ID,
			Actor:        suirenAuthor,
			Kind:         model.ReactionKindLike,
			OriginalKind: model.ReactionKindLike,
			Protocol:     model.ProtocolATProto,
			CreatedAt:    now.Add(-10 * time.Minute),
		},
	}
	for i := range reactions {
		st.AddReaction(&reactions[i])
	}

	st.AddFollow(&model.Follow{
		ID:        model.NewID("follow"),
		Follower:  suirenAuthor,
		Followee:  mapper.AuthorFromProfile(&alice),
		Protocol:  model.ProtocolActivityPub,
		CreatedAt: now.Add(-30 * time.Hour),
	})
	return nil
}
