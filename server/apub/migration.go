package apub

import (
	"context"
	"encoding/json"

	"github.com/knotia-project/knotia/server/model"
)

// DeliverMove sends an ActivityStreams Move activity from account to its remote
// ActivityPub followers, pointing at targetActorURL (the successor actor).
func (s *Service) DeliverMove(ctx context.Context, account *model.Account, targetActorURL string) []model.Delivery {
	now := s.clock()
	if targetActorURL == "" {
		return nil
	}
	raw, _ := json.Marshal(targetActorURL)
	activity := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/move/" + model.RandomToken(8),
		Type:    "Move",
		Actor:   s.actorURL(account),
		Object:  raw,
		To:      []string{s.followersURL(account)},
	}
	followers := s.remoteFollowers(account.ID)
	deliveries := make([]model.Delivery, 0, len(followers))
	seenInbox := make(map[string]bool)
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "move", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
		}
		if !s.store.IsInstanceAllowed(HostFromURL(f.Follower.ID)) {
			d.Status = model.DeliveryRefused
			d.Reason = "instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		remote, err := s.fetchActor(ctx, f.Follower.ID)
		inbox := preferredInbox(remote)
		if err != nil || inbox == "" {
			d.Status = model.DeliveryFailed
			if err != nil {
				d.Reason = err.Error()
			} else {
				d.Reason = "remote actor has no inbox"
			}
		} else if seenInbox[inbox] {
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = activity.ID
			d.Reason = "shared inbox (deduplicated)"
		} else if err := s.deliverActivity(ctx, account, inbox, activity); err != nil {
			d.Status = model.DeliveryFailed
			d.Reason = err.Error()
		} else {
			seenInbox[inbox] = true
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = activity.ID
		}
		s.recordDelivery(account.ID, inbox, activity, &d)
		deliveries = append(deliveries, d)
	}
	return deliveries
}

// applyMove handles an inbound Move from a remote actor: local follow edges
// pointing at the old actor are redirected to the successor actor.
func (s *Service) applyMove(ctx context.Context, act *Activity, remote *Actor) error {
	targetID := ObjectID(act.Object)
	if targetID == "" {
		return nil
	}
	var targetAuthor model.Author
	if local := s.localAccountFromActorURL(targetID); local != nil {
		targetAuthor = model.AuthorFromAccount(local)
	} else {
		target, err := s.fetchActor(ctx, targetID)
		if err != nil {
			s.logger.Debug("apub: Move target actor could not be fetched", "actor", targetID, "err", err)
			return nil
		}
		targetAuthor = s.remoteAuthor(target)
	}
	if moved := s.store.RedirectFollowee(remote.ID, targetAuthor, s.clock()); moved > 0 {
		s.logger.Info("apub: moved followers after Move", "from", remote.ID, "to", targetAuthor.ID, "count", moved)
	}
	return nil
}
