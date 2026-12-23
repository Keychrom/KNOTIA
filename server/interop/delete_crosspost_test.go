package interop_test

import (
	"context"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type bridgeNostrFake struct {
	*fakeAdapter
	configured bool
	pubkey     string
	deleted    [][]string
}

func (b *bridgeNostrFake) BridgeInfo() (bool, string, string) {
	return b.configured, b.pubkey, "npub1bridge"
}

func (b *bridgeNostrFake) PublishBridgeDeletion(ctx context.Context, eventIDs []string) (string, int, int, error) {
	b.deleted = append(b.deleted, append([]string(nil), eventIDs...))
	return "del-event", 1, 1, nil
}

func TestDeletePostPropagatesATProtoAndNostrBridge(t *testing.T) {
	atproto := newFake(model.ProtocolATProto, []model.Visibility{model.VisibilityPublic}, fullSupports())
	nostrBase := newFake(model.ProtocolNostr, []model.Visibility{model.VisibilityPublic}, fullSupports())
	nostrBridge := &bridgeNostrFake{fakeAdapter: nostrBase, configured: true, pubkey: "bridgepub"}
	env := newTestEnv(t, atproto, nostrBridge)
	acc := env.createAccount(t, "deleter")
	env.linkIdentity(t, acc.ID, model.ProtocolATProto, "did:plc:deleter", true)
	ctx := context.Background()

	res, err := env.router.CreatePost(ctx, acc.ID, interop.PublishInput{
		Content: "delete across services", Visibility: model.VisibilityPublic, Targets: []string{"knotia", "atproto"},
	})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	postID := res.Post.ID
	if len(atproto.deletes) != 0 {
		t.Fatalf("no delete before post deletion")
	}
	// Register a Nostr bridge crosspost for the same native post.
	env.store.AddDelivery(model.Delivery{
		ID: "cp-nostr", AccountID: acc.ID, PostID: postID, Protocol: model.ProtocolNostr,
		Capability: "crosspost", Target: "bridge:bridgepub", RemoteObjectID: "nostr-event-1",
		Status: model.DeliveryDelivered, CreatedAt: env.now,
	})

	deliveries, err := env.router.DeletePostWithDeliveries(ctx, acc.ID, postID)
	if err != nil {
		t.Fatalf("DeletePostWithDeliveries: %v", err)
	}
	if len(atproto.deletes) != 1 || !strings.HasPrefix(atproto.deletes[0].Target.Identifier, "ext:") {
		t.Errorf("atproto deletes = %+v", atproto.deletes)
	}
	if len(nostrBridge.deleted) != 1 || len(nostrBridge.deleted[0]) != 1 || nostrBridge.deleted[0][0] != "nostr-event-1" {
		t.Errorf("nostr bridge deletions = %+v", nostrBridge.deleted)
	}
	var apDel, nostrDel bool
	for _, d := range deliveries {
		if d.Protocol == model.ProtocolATProto && d.Capability == "delete" && d.Status == model.DeliveryDelivered {
			apDel = true
		}
		if d.Protocol == model.ProtocolNostr && d.Capability == "delete" && d.Status == model.DeliveryDelivered {
			nostrDel = true
		}
	}
	if !apDel || !nostrDel {
		t.Errorf("delete deliveries = %+v, want ATProto and Nostr delivered", deliveries)
	}
	// Post must be soft-deleted.
	post, err := env.store.GetPost(postID)
	if err != nil || !post.Deleted {
		t.Errorf("post should be marked deleted: post=%+v err=%v", post, err)
	}
}
