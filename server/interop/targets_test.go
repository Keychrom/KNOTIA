package interop_test

import (
	"context"
	"errors"
	"testing"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

type nativeSpy struct{ calls int }

func (s *nativeSpy) DeliverPost(context.Context, *model.Account, model.Post, *model.Post) []model.Delivery {
	s.calls++
	return nil
}
func (s *nativeSpy) DeliverDelete(context.Context, *model.Account, model.Post) []model.Delivery {
	return nil
}
func (s *nativeSpy) DeliverUpdate(context.Context, *model.Account, model.Post) []model.Delivery {
	return nil
}
func (s *nativeSpy) DeliverReaction(context.Context, *model.Account, model.Post, string, string) *model.Delivery {
	return nil
}
func (s *nativeSpy) DeliverVote(context.Context, *model.Account, model.Post, []string) *model.Delivery {
	return nil
}
func (s *nativeSpy) FollowRemote(context.Context, *model.Account, string, string) (*model.Follow, *model.Delivery, error) {
	return nil, nil, nil
}

type apubSpy struct{ calls int }

func (s *apubSpy) DeliverPost(context.Context, *model.Account, model.Post, *model.Post) []model.Delivery {
	s.calls++
	return nil
}
func (s *apubSpy) DeliverDelete(context.Context, *model.Account, model.Post) []model.Delivery {
	return nil
}
func (s *apubSpy) DeliverUpdate(context.Context, *model.Account, model.Post) []model.Delivery {
	return nil
}
func (s *apubSpy) DeliverReply(context.Context, *model.Account, model.Post, model.Post) *model.Delivery {
	return nil
}
func (s *apubSpy) DeliverReaction(context.Context, *model.Account, model.Post, string, string) *model.Delivery {
	return nil
}
func (s *apubSpy) FollowRemote(context.Context, *model.Account, string) (*model.Follow, *model.Delivery, error) {
	return nil, nil, nil
}

func TestCreatePostDeliveryTargets(t *testing.T) {
	atproto := newFake(model.ProtocolATProto, []model.Visibility{model.VisibilityPublic}, fullSupports())
	env := newTestEnv(t, atproto)
	acc := env.createAccount(t, "targets")
	env.linkIdentity(t, acc.ID, model.ProtocolATProto, "did:plc:targets", true)
	native := &nativeSpy{}
	apub := &apubSpy{}
	env.router.SetNativeFederation(native)
	env.router.SetActivityPubFederation(apub)

	// Concrnt-only target: no native KNOTIA, no ActivityPub and no linked-identity delivery.
	res, err := env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content: "concrnt only", Visibility: model.VisibilityPublic, Targets: []string{"concrnt", "matrix"},
	})
	if err != nil {
		t.Fatalf("CreatePost concrnt-only: %v", err)
	}
	if len(res.Deliveries) != 0 || native.calls != 0 || apub.calls != 0 || atproto.countPublished() != 0 {
		t.Errorf("concrnt-only fanout: deliveries=%d native=%d apub=%d atproto=%d", len(res.Deliveries), native.calls, apub.calls, atproto.countPublished())
	}

	// KNOTIA only: native KNP delivery, no ActivityPub and no linked identities.
	res, err = env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content: "knotia only", Visibility: model.VisibilityPublic, Targets: []string{"knotia"},
	})
	if err != nil {
		t.Fatalf("CreatePost knotia-only: %v", err)
	}
	if native.calls != 1 || apub.calls != 0 || atproto.countPublished() != 0 || len(res.Deliveries) != 0 {
		t.Errorf("knotia-only fanout: deliveries=%d native=%d apub=%d atproto=%d", len(res.Deliveries), native.calls, apub.calls, atproto.countPublished())
	}

	// ActivityPub only: AP delivery, no native KNP.
	if _, err := env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content: "ap only", Visibility: model.VisibilityPublic, Targets: []string{"activitypub"},
	}); err != nil {
		t.Fatalf("CreatePost ap-only: %v", err)
	}
	if native.calls != 1 || apub.calls != 1 || atproto.countPublished() != 0 {
		t.Errorf("ap-only fanout: native=%d apub=%d atproto=%d", native.calls, apub.calls, atproto.countPublished())
	}

	// All three: each selected destination receives one delivery path.
	res, err = env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content: "multi", Visibility: model.VisibilityPublic, Targets: []string{"knotia", "activitypub", "atproto"},
	})
	if err != nil {
		t.Fatalf("CreatePost multi: %v", err)
	}
	if native.calls != 2 || apub.calls != 2 || atproto.countPublished() != 1 || len(res.Deliveries) != 1 {
		t.Errorf("multi fanout: deliveries=%d native=%d apub=%d atproto=%d", len(res.Deliveries), native.calls, apub.calls, atproto.countPublished())
	}

	// Unknown target is rejected.
	_, err = env.router.CreatePost(context.Background(), acc.ID, interop.PublishInput{
		Content: "bad", Visibility: model.VisibilityPublic, Targets: []string{"bogus"},
	})
	if !errors.Is(err, interop.ErrInvalidInput) {
		t.Errorf("unknown target err = %v, want ErrInvalidInput", err)
	}
}
