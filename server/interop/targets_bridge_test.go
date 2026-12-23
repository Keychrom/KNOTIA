package interop_test

import (
	"context"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type bridgeATProtoFake struct {
	*fakeAdapter
	configured bool
	contents   []string
	attrs      []string
}

func (b *bridgeATProtoFake) BridgeConfigured() bool { return b.configured }

func (b *bridgeATProtoFake) PublishBridge(ctx context.Context, content, attribution string) (*adapter.DeliveryResult, error) {
	b.contents = append(b.contents, content)
	b.attrs = append(b.attrs, attribution)
	return &adapter.DeliveryResult{Protocol: model.ProtocolATProto, ObjectID: "at://bridge/post/1", Delivered: true}, nil
}

func TestATProtoBridgeFallbackDelivery(t *testing.T) {
	base := newFake(model.ProtocolATProto, []model.Visibility{model.VisibilityPublic}, fullSupports())
	bridge := &bridgeATProtoFake{fakeAdapter: base, configured: true}
	env := newTestEnv(t, bridge)
	acc := env.createAccount(t, "bridgeuser")
	ctx := context.Background()

	// Explicit atproto target without a linked identity uses the bridge.
	res, err := env.router.CreatePost(ctx, acc.ID, interop.PublishInput{
		Content: "bridge hello", Visibility: model.VisibilityPublic, Targets: []string{"atproto"},
	})
	if err != nil {
		t.Fatalf("CreatePost: %v", err)
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Protocol != model.ProtocolATProto || res.Deliveries[0].Status != model.DeliveryDelivered {
		t.Fatalf("deliveries = %+v", res.Deliveries)
	}
	if len(bridge.contents) != 1 || bridge.contents[0] != "bridge hello" || !strings.Contains(bridge.attrs[0], "bridgeuser") {
		t.Errorf("bridge publish = contents %v attrs %v", bridge.contents, bridge.attrs)
	}

	// Legacy fan-out (no targets) also mirrors through the configured bridge.
	res, err = env.router.CreatePost(ctx, acc.ID, interop.PublishInput{
		Content: "legacy hello", Visibility: model.VisibilityPublic,
	})
	if err != nil {
		t.Fatalf("CreatePost legacy: %v", err)
	}
	if len(bridge.contents) != 2 {
		t.Errorf("legacy bridge publish count = %d", len(bridge.contents))
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Status != model.DeliveryDelivered {
		t.Errorf("legacy deliveries = %+v", res.Deliveries)
	}

	// Non-public posts are refused for AT Protocol.
	res, err = env.router.CreatePost(ctx, acc.ID, interop.PublishInput{
		Content: "followers only", Visibility: model.VisibilityFollowers, Targets: []string{"atproto"},
	})
	if err != nil {
		t.Fatalf("CreatePost followers: %v", err)
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Status != model.DeliveryRefused {
		t.Errorf("followers deliveries = %+v", res.Deliveries)
	}
	if len(bridge.contents) != 2 {
		t.Errorf("non-public post should not call bridge")
	}

	// Explicit target with bridge unconfigured reports a refused delivery.
	unconfiguredBase := newFake(model.ProtocolATProto, []model.Visibility{model.VisibilityPublic}, fullSupports())
	unconfigured := &bridgeATProtoFake{fakeAdapter: unconfiguredBase, configured: false}
	env2 := newTestEnv(t, unconfigured)
	acc2 := env2.createAccount(t, "nobridge")
	res, err = env2.router.CreatePost(ctx, acc2.ID, interop.PublishInput{
		Content: "no bridge", Visibility: model.VisibilityPublic, Targets: []string{"atproto"},
	})
	if err != nil {
		t.Fatalf("CreatePost no bridge: %v", err)
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Status != model.DeliveryRefused {
		t.Errorf("unconfigured deliveries = %+v", res.Deliveries)
	}
}
