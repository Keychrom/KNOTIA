package apub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
)

// relayRenewalInterval is how often an active relay Follow subscription is
// refreshed even when the relay already accepted it. Persisted Follow state is
// reused across restarts until this interval elapses.
const relayRenewalInterval = 24 * time.Hour

// enabledRelays returns the admin-configured, enabled ActivityPub relay URLs
// (Mastodon/Misskey-style inbox URLs).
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

// relayActor resolves the actor document for a configured relay. Admins often
// paste the relay's /inbox URL instead of its actor URL; in that case we try
// common actor URL variants derived from the inbox URL and cache the resolved
// actor under the configured URL.
func (s *Service) relayActor(ctx context.Context, rawURL string) (*Actor, error) {
	actor, err := s.fetchActor(ctx, rawURL)
	if err == nil && preferredInbox(actor) != "" {
		return actor, nil
	}
	candidates := make([]string, 0, 3)
	if u, perr := url.Parse(strings.TrimSpace(rawURL)); perr == nil && u.Host != "" {
		p := strings.TrimRight(u.Path, "/")
		if strings.HasSuffix(p, "/inbox") {
			trimmed := *u
			trimmed.Path = strings.TrimSuffix(p, "/inbox")
			if trimmed.Path == "" {
				trimmed.Path = "/"
			}
			candidates = append(candidates, trimmed.String())
			actorCand := *u
			actorCand.Path = "/actor"
			actorCand.RawQuery = ""
			candidates = append(candidates, actorCand.String())
			relCand := *u
			relCand.Path = p + "/actor"
			relCand.RawQuery = ""
			candidates = append(candidates, relCand.String())
		} else if p == "" || p == "/" {
			actorCand := *u
			actorCand.Path = "/actor"
			candidates = append(candidates, actorCand.String())
		}
	}
	seen := map[string]bool{rawURL: true}
	for _, candidate := range candidates {
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		a, aerr := s.fetchActor(ctx, candidate)
		if aerr != nil || preferredInbox(a) == "" {
			continue
		}
		now := s.clock()
		s.mu.Lock()
		s.actors[rawURL] = actorCacheEntry{actor: a, fetchedAt: now}
		s.mu.Unlock()
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("apub: relay actor %s has no inbox", rawURL)
}

func (s *Service) isEnabledRelayActor(ctx context.Context, actorURL string) bool {
	actorURL = strings.TrimRight(strings.TrimSpace(actorURL), "/")
	if actorURL == "" {
		return false
	}
	for _, relay := range s.enabledRelays() {
		actor, err := s.relayActor(ctx, relay.URL)
		if err == nil && actor != nil && strings.TrimRight(actor.ID, "/") == actorURL {
			return true
		}
	}
	return false
}

func (s *Service) relaySubscriber() *model.Account {
	accounts := s.store.ListAccounts()
	var admin, any *model.Account
	for i := range accounts {
		a := accounts[i]
		if a.Disabled {
			continue
		}
		cp := a
		if any == nil || a.CreatedAt.Before(any.CreatedAt) {
			any = &cp
		}
		if a.Role == model.RoleAdmin && (admin == nil || a.CreatedAt.Before(admin.CreatedAt)) {
			admin = &cp
		}
	}
	if admin != nil {
		return admin
	}
	return any
}

// relayInboxURL prefers the Mastodon/Misskey-style inbox URL configured by the
// admin (anything ending in /inbox) and falls back to the inbox advertised by
// the relay actor document.
func relayInboxURL(rawURL string, actor *Actor) string {
	rawURL = strings.TrimSpace(rawURL)
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		if strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/inbox") {
			return rawURL
		}
	}
	return preferredInbox(actor)
}

func (s *Service) recordRelayDelivery(accountID, targetHost, capability, status, reason, remoteID string) {
	s.store.AddDelivery(model.Delivery{
		ID:             model.NewID("delivery"),
		AccountID:      accountID,
		Protocol:       model.ProtocolActivityPub,
		Capability:     capability,
		Target:         targetHost,
		Status:         status,
		Reason:         reason,
		RemoteObjectID: remoteID,
		CreatedAt:      s.clock(),
	})
}

// SyncRelays ensures KNOTIA follows every enabled AP relay (the relay protocol
// subscription handshake) and unsubscribes relays that were disabled/removed.
// It is safe to call repeatedly; per-process state prevents duplicate Follows.
func (s *Service) SyncRelays(ctx context.Context, relays []model.Relay) {
	account := s.relaySubscriber()
	if account == nil {
		return
	}
	desired := make(map[string]bool)
	for _, relay := range relays {
		if relay.Protocol != model.ProtocolActivityPub || !relay.Enabled || relay.URL == "" {
			continue
		}
		// Refresh from the store so persisted Follow/Accept state is always
		// current even when the caller passes a stale relay list.
		if stored, serr := s.store.GetRelay(relay.ID); serr == nil && stored != nil {
			relay = *stored
			if !relay.Enabled || relay.URL == "" {
				continue
			}
		}
		actor, err := s.relayActor(ctx, relay.URL)
		inbox := relayInboxURL(relay.URL, actor)
		if err != nil || actor == nil || inbox == "" {
			reason := "relay actor has no inbox"
			if err != nil {
				reason = err.Error()
			}
			s.logger.Warn("apub: relay actor resolution failed", "relay", relay.URL, "err", reason)
			s.recordRelayDelivery(account.ID, HostFromURL(relay.URL), "relay_follow", model.DeliveryFailed, reason, "")
			continue
		}
		// Store the Mastodon/Misskey-style inbox URL (converting an actor URL
		// entry to the inbox URL advertised by the relay actor document).
		if inbox != relay.URL {
			if updated, uerr := s.store.UpdateRelayURL(relay.ID, inbox); uerr == nil && updated != nil {
				relay = *updated
			}
		}
		desired[relay.ID] = true
		if host := HostFromURL(actor.ID); host != "" && !s.store.IsInstanceAllowed(host) {
			s.logger.Warn("apub: relay disabled by federation policy", "relay", actor.ID, "host", host)
			continue
		}
		s.relayMu.Lock()
		existing := s.relaySubs[relay.ID]
		s.relayMu.Unlock()
		// Restore the in-process subscription from persisted state after a
		// restart so a recent Follow is not duplicated.
		if existing == nil && relay.FollowID != "" && relay.FollowSentAt != nil {
			s.relayMu.Lock()
			s.relaySubs[relay.ID] = &relaySubscription{
				relayID:   relay.ID,
				actorID:   actor.ID,
				inbox:     inbox,
				followID:  relay.FollowID,
				accountID: account.ID,
			}
			existing = s.relaySubs[relay.ID]
			s.relayMu.Unlock()
			s.logger.Info("apub: relay subscription restored", "relay", actor.ID, "inbox", inbox, "follow_id", relay.FollowID)
		}
		renewal := false
		if existing != nil && existing.actorID == actor.ID {
			// Keep the subscription alive: reuse it for 24 hours, then renew.
			if relay.FollowSentAt == nil || s.clock().Sub(*relay.FollowSentAt) < relayRenewalInterval {
				continue
			}
			renewal = true
		}
		followID := s.instanceURL + "/ap/activities/relay-follow/" + model.RandomToken(8)
		// Mastodon-compatible relay subscription: a Follow whose object is the
		// ActivityStreams Public collection, delivered to the relay inbox.
		follow := Activity{
			Context: []any{ASContext, SecurityContext},
			ID:      followID,
			Type:    "Follow",
			Actor:   s.actorURL(account),
			Object:  rawString(PublicCollection),
		}
		if err := s.deliverActivity(ctx, account, inbox, follow); err != nil {
			s.logger.Warn("apub: relay follow delivery failed", "relay", actor.ID, "inbox", inbox, "err", err)
			s.recordRelayDelivery(account.ID, HostFromURL(inbox), "relay_follow", model.DeliveryFailed, err.Error(), followID)
			continue
		}
		sentAt := s.clock()
		if updated, uerr := s.store.UpdateRelayFollow(relay.ID, followID, sentAt); uerr == nil && updated != nil {
			relay = *updated
		}
		s.recordRelayDelivery(account.ID, HostFromURL(inbox), "relay_follow", model.DeliveryDelivered, "", followID)
		s.relayMu.Lock()
		s.relaySubs[relay.ID] = &relaySubscription{
			relayID:   relay.ID,
			actorID:   actor.ID,
			inbox:     inbox,
			followID:  followID,
			accountID: account.ID,
		}
		s.relayMu.Unlock()
		if renewal {
			s.logger.Info("apub: relay subscription renewed", "relay", actor.ID, "inbox", inbox, "follow_id", followID)
		} else {
			s.logger.Info("apub: relay subscription sent", "relay", actor.ID, "inbox", inbox, "follow_id", followID)
		}
	}

	// Unsubscribe relays that were removed or disabled in this process.
	s.relayMu.Lock()
	stale := make([]*relaySubscription, 0)
	for id, sub := range s.relaySubs {
		if !desired[id] {
			stale = append(stale, sub)
			delete(s.relaySubs, id)
		}
	}
	s.relayMu.Unlock()
	for _, sub := range stale {
		s.sendRelayUndo(ctx, sub)
	}
}

func (s *Service) sendRelayUndo(ctx context.Context, sub *relaySubscription) {
	account, err := s.store.GetAccount(sub.accountID)
	if err != nil {
		return
	}
	inner, _ := json.Marshal(map[string]any{
		"id": sub.followID, "type": "Follow", "actor": s.actorURL(account), "object": PublicCollection,
	})
	undo := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/relay-undo/" + model.RandomToken(8),
		Type:    "Undo",
		Actor:   s.actorURL(account),
		Object:  inner,
	}
	if err := s.deliverActivity(ctx, account, sub.inbox, undo); err != nil {
		s.recordRelayDelivery(account.ID, HostFromURL(sub.actorID), "relay_unfollow", model.DeliveryFailed, err.Error(), undo.ID)
		return
	}
	s.store.ClearRelayFollow(sub.relayID)
	s.recordRelayDelivery(account.ID, HostFromURL(sub.actorID), "relay_unfollow", model.DeliveryDelivered, "", undo.ID)
}

// handleRelayAccept processes an ActivityStreams Accept from a configured
// relay whose object is one of our relay Follow activity IDs.
func (s *Service) handleRelayAccept(act *Activity) bool {
	followID := ObjectID(act.Object)
	if followID == "" {
		return false
	}
	relayID, actorID, accountID := "", "", ""
	s.relayMu.Lock()
	for id, sub := range s.relaySubs {
		if sub.followID == followID {
			relayID, actorID, accountID = id, sub.actorID, sub.accountID
			break
		}
	}
	s.relayMu.Unlock()
	if relayID == "" {
		for _, r := range s.store.ListRelays(model.ProtocolActivityPub) {
			if r.FollowID == followID {
				relayID, actorID = r.ID, r.URL
				break
			}
		}
	}
	if relayID == "" {
		return false
	}
	updated, err := s.store.MarkRelayAccepted(relayID, s.clock())
	if err != nil {
		return false
	}
	if actorID == "" && updated != nil {
		actorID = updated.URL
	}
	s.recordRelayDelivery(accountID, HostFromURL(actorID), "relay_accept", model.DeliveryDelivered, "", followID)
	s.logger.Info("apub: relay subscription accepted", "relay", actorID, "follow_id", followID)
	return true
}

// applyRelayedAnnounce handles a relay-authored Announce (LitePub/FEP-1b12
// style wrappers) by fetching the announced object from its origin, verifying
// the original author and ingesting it as a normal Create/Note.
func (s *Service) applyRelayedAnnounce(ctx context.Context, act *Activity) error {
	objectID := ObjectID(act.Object)
	if objectID == "" || (!strings.HasPrefix(objectID, "http://") && !strings.HasPrefix(objectID, "https://")) {
		return nil
	}
	canonical := interop.CanonicalRemoteID(model.ProtocolActivityPub, objectID)
	if existing, err := s.store.GetPost(canonical); err == nil && !existing.Deleted {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, objectID, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`)
	req.Header.Set("User-Agent", "KNOTIA/0.3")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("apub: relayed object %s status %d", objectID, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if err != nil {
		return err
	}
	var envelope struct {
		Type         string          `json:"type"`
		Actor        string          `json:"actor"`
		Object       json.RawMessage `json:"object"`
		AttributedTo string          `json:"attributedTo"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("apub: decode relayed object %s: %w", objectID, err)
	}
	switch envelope.Type {
	case "Create":
		var nested Activity
		if err := json.Unmarshal(data, &nested); err != nil {
			return fmt.Errorf("%w: relayed create is malformed", ErrInvalidActivity)
		}
		if nested.Actor == "" {
			nested.Actor = ObjectString(nested.Object, "attributedTo")
		}
		if nested.Actor == "" {
			return fmt.Errorf("%w: relayed create has no actor", ErrInvalidActivity)
		}
		remote, err := s.fetchActor(ctx, nested.Actor)
		if err != nil {
			return err
		}
		return s.applyCreate(ctx, &nested, remote)
	case "Note", "Question", "Article", "Page":
		var note Note
		if err := json.Unmarshal(data, &note); err != nil {
			return fmt.Errorf("%w: relayed note is malformed", ErrInvalidActivity)
		}
		if note.AttributedTo == "" {
			return fmt.Errorf("%w: relayed note has no attributedTo", ErrInvalidActivity)
		}
		remote, err := s.fetchActor(ctx, note.AttributedTo)
		if err != nil {
			return err
		}
		createAct := Activity{
			ID:     act.ID + "#create",
			Type:   "Create",
			Actor:  note.AttributedTo,
			Object: json.RawMessage(data),
		}
		return s.applyCreate(ctx, &createAct, remote)
	default:
		return nil
	}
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
		remote, err := s.relayActor(ctx, relay.URL)
		inbox := relayInboxURL(relay.URL, remote)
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
