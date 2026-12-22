package knp

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// DeliverMove sends a Move activity to remote KNOTIA followers, telling their
// instances to redirect follow edges from account to target.
func (s *Service) DeliverMove(ctx context.Context, account *model.Account, target model.Author) []model.Delivery {
	now := s.clock()
	targets := make(map[string][]string)
	for _, f := range s.store.ListFollowers(account.ID) {
		if f.Follower.Protocol == model.ProtocolKnotia && f.Follower.LocalAccountID == "" && f.Follower.Instance != "" {
			targets[f.Follower.Instance] = append(targets[f.Follower.Instance], f.Follower.ID)
		}
	}
	deliveries := make([]model.Delivery, 0, len(targets))
	for domain, to := range targets {
		sort.Strings(to)
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID,
			Protocol: model.ProtocolKnotia, Capability: "move", Target: domain, CreatedAt: now,
		}
		if !s.store.IsInstanceAllowed(domain) {
			d.Status = model.DeliveryRefused
			d.Reason = "instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		act, err := NewActivity(ActivityMove, account.ID, target, to, now)
		if err != nil {
			d.Status = model.DeliveryFailed
			d.Reason = err.Error()
		} else if err := s.client.SendActivity(ctx, domain, act); err != nil {
			d.Status = model.DeliveryFailed
			d.Reason = err.Error()
		} else {
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = act.ID
		}
		s.store.AddDelivery(d)
		if d.Status == model.DeliveryFailed && act != nil {
			s.scheduleRetry(&d, domain, act)
		}
		deliveries = append(deliveries, d)
	}
	return deliveries
}

// applyMove updates local follow edges that point at the moved remote actor so
// they point at the successor account described in the Move object.
func (s *Service) applyMove(a *Activity) error {
	var target model.Author
	if err := json.Unmarshal(a.Object, &target); err != nil || strings.TrimSpace(target.ID) == "" {
		return fmt.Errorf("%w: move object needs a target author", ErrInvalidActivity)
	}
	if target.Protocol == "" {
		target.Protocol = model.ProtocolKnotia
	}
	if target.Instance == "" {
		handle := strings.TrimPrefix(strings.TrimSpace(target.Handle), "@")
		if parts := strings.Split(handle, "@"); len(parts) == 2 {
			target.Instance = strings.ToLower(parts[1])
		}
	}
	now := s.clock()
	if moved := s.store.RedirectFollowee(a.Actor, target, now); moved > 0 {
		s.logger.Info("knp: moved followers after Move", "from", a.Actor, "to", target.ID, "count", moved)
	}
	return nil
}
