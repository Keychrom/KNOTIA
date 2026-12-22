package interop

import (
	"context"

	"github.com/knotia-project/knotia/server/model"
)

// NativeFederation delivers activities to other KNOTIA instances over KNP
// (the KNOTIA Network Protocol). Implementations live in server/knp; the
// interface is defined here so the router does not depend on KNP directly.
type NativeFederation interface {
	// DeliverPost sends a Create activity for a native post to remote audiences
	// (remote followers of the author, and the origin instance of replyTo when
	// the post is a reply to a remote KNOTIA post).
	DeliverPost(ctx context.Context, account *model.Account, post model.Post, replyTo *model.Post) []model.Delivery

	// DeliverDelete sends a Delete activity for a native post to remote
	// followers of its author.
	DeliverDelete(ctx context.Context, account *model.Account, post model.Post) []model.Delivery

	// DeliverUpdate sends an Update activity for an edited native post to
	// remote followers of its author.
	DeliverUpdate(ctx context.Context, account *model.Account, post model.Post) []model.Delivery

	// DeliverReaction sends Like / EmojiReact / Announce for a remote KNOTIA post.
	DeliverReaction(ctx context.Context, account *model.Account, target model.Post, kind, emoji string) *model.Delivery

	// DeliverVote sends a Vote activity for a poll on a remote KNOTIA post.
	DeliverVote(ctx context.Context, account *model.Account, target model.Post, optionIDs []string) *model.Delivery

	// FollowRemote resolves a remote KNOTIA handle on domain and sends a Follow
	// activity to that instance.
	FollowRemote(ctx context.Context, account *model.Account, handle, domain string) (*model.Follow, *model.Delivery, error)
}

// ActivityPubFederation delivers native posts to remote ActivityPub followers
// (actor inboxes) and performs outbound interactions with remote ActivityPub
// accounts. Implemented by server/apub.
type ActivityPubFederation interface {
	DeliverPost(ctx context.Context, account *model.Account, post model.Post, replyTo *model.Post) []model.Delivery
	DeliverDelete(ctx context.Context, account *model.Account, post model.Post) []model.Delivery
	DeliverUpdate(ctx context.Context, account *model.Account, post model.Post) []model.Delivery
	FollowRemote(ctx context.Context, account *model.Account, identifier string) (*model.Follow, *model.Delivery, error)
	DeliverReply(ctx context.Context, account *model.Account, post model.Post, target model.Post) *model.Delivery
	DeliverReaction(ctx context.Context, account *model.Account, target model.Post, kind, emoji string) *model.Delivery
}
