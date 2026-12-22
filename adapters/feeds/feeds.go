// Package feeds provides capability-only adapters for RSS and Atom. Feed
// subscriptions are managed by server/feeds (ingestion) and server/api
// (outbound feeds); these adapters expose the protocols in the capability
// matrix as read-only feed sources.
package feeds

import (
	"context"
	"fmt"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

type feedAdapter struct {
	protocol model.Protocol
}

// NewRSS returns the RSS adapter.
func NewRSS() adapter.Adapter { return &feedAdapter{protocol: model.ProtocolRSS} }

// NewAtom returns the Atom adapter.
func NewAtom() adapter.Adapter { return &feedAdapter{protocol: model.ProtocolAtom} }

func (a *feedAdapter) Protocol() model.Protocol { return a.protocol }

func (a *feedAdapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:     a.protocol,
		DisplayName:  a.protocol.DisplayName(),
		Supports:     map[adapter.Capability]adapter.SupportLevel{},
		Visibilities: []model.Visibility{model.VisibilityPublic},
		Notes: map[adapter.Capability]string{
			adapter.CapPublish: fmt.Sprintf("%s is a read-only feed source; KNOTIA publishes outbound feeds at /feed.xml and /atom.xml", a.protocol.DisplayName()),
		},
	}, nil
}

func (a *feedAdapter) unsupported() error {
	return &adapter.CapabilityError{Protocol: a.protocol, Reason: "RSS/Atom feeds are read-only sources managed by the feed subscription API"}
}

func (a *feedAdapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}

func (a *feedAdapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, a.unsupported()
}
