package apub

import (
	"context"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// enabledRelays returns the admin-configured, enabled ActivityPub relay actor
// URLs.
func (s *Service) enabledRelays() []model.Relay {
	all := s.store.ListRelays(model.ProtocolActivityPub)
	out := make([]model.Relay, 0, len(all))
	for _, r := range all {
		if r.Enabled && r.URL != "" {
			out = append(out, r)
		}
	}
	return out
}

// deliverToRelays delivers a public activity to every enabled ActivityPub
// relay. Relays only ever receive public posts; narrower visibilities are
// never widened to relays.
func (s *Service) deliverToRelays(ctx context.Context, account *model.Account, activity Activity, capability string, now time.Time) []model.Delivery {
	relays := s.enabledRelays()
	if len(relays) == 0 {
		return nil
	}
	deliveries := make([]model.Delivery, 0, len(relays))
	seenInbox := make(map[string]bool)
	for _, relay := range relays {
		host := HostFromURL(relay.URL)
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: capability, Target: host, CreatedAt: now,
		}
		if host == "" || !s.store.IsInstanceAllowed(host) {
			d.Status = model.DeliveryRefused
			d.Reason = "relay instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		remote, err := s.fetchActor(ctx, relay.URL)
		inbox := preferredInbox(remote)
		if err != nil || inbox == "" {
			d.Status = model.DeliveryFailed
			if err != nil {
				d.Reason = "relay actor: " + err.Error()
			} else {
				d.Reason = "relay actor has no inbox"
			}
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		if seenInbox[inbox] {
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = activity.ID
			d.Reason = "relay inbox (deduplicated)"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		if err := s.deliverActivity(ctx, account, inbox, activity); err != nil {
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
