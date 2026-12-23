// Package migration implements account Move: the old account is marked with a
// successor redirect, local follow edges are transferred to the successor, and
// Move activities are delivered to remote KNOTIA and ActivityPub followers.
package migration

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// Service coordinates account migration across local storage, KNP and
// ActivityPub.
type Service struct {
	store    *store.Memory
	knp      *knp.Service
	apub     *apub.Service
	resolver *interop.IdentityResolver
	domain   string
	clock    func() time.Time
	logger   *slog.Logger
}

// NewService creates an account migration service.
func NewService(st *store.Memory, knpSvc *knp.Service, apubSvc *apub.Service, resolver *interop.IdentityResolver, domain string, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store: st, knp: knpSvc, apub: apubSvc, resolver: resolver,
		domain: strings.ToLower(strings.TrimSpace(domain)), clock: clock, logger: logger,
	}
}

type target struct {
	Author         model.Author
	LocalAccountID string
	ActorURL       string
}

func (s *Service) resolveTarget(ctx context.Context, raw string) (*target, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: target account is required", interop.ErrInvalidInput)
	}
	// Allow a bare local username as a convenience.
	if !strings.ContainsAny(raw, "@:") {
		if local, err := s.store.GetAccountByUsername(strings.TrimPrefix(raw, "@")); err == nil {
			actorURL := ""
			if s.apub != nil {
				actorURL = s.apub.ActorURL(local)
			}
			return &target{Author: model.AuthorFromAccount(local), LocalAccountID: local.ID, ActorURL: actorURL}, nil
		}
	}
	parsed, err := s.resolver.Parse(raw)
	if err != nil {
		return nil, err
	}
	switch parsed.Protocol {
	case model.ProtocolKnotia:
		var local *model.Account
		if strings.HasPrefix(parsed.Identifier, "urn:knotia:") {
			local, _ = s.store.GetAccount(parsed.Identifier)
		} else {
			handle := parsed.Handle
			if handle == "" {
				handle = parsed.Identifier
			}
			local, _ = s.store.GetAccountByHandle(handle)
		}
		if local != nil {
			actorURL := ""
			if s.apub != nil {
				actorURL = s.apub.ActorURL(local)
			}
			return &target{Author: model.AuthorFromAccount(local), LocalAccountID: local.ID, ActorURL: actorURL}, nil
		}
		instance := parsed.Instance
		if instance == "" || instance == s.domain {
			return nil, fmt.Errorf("%w: target account was not found", interop.ErrNotFound)
		}
		if s.knp == nil {
			return nil, fmt.Errorf("%w: KNP federation is not configured", interop.ErrInvalidInput)
		}
		handle := parsed.Handle
		if handle == "" {
			handle = parsed.Identifier
		}
		doc, err := s.knp.Client().FetchUser(ctx, instance, handle)
		if err != nil {
			return nil, fmt.Errorf("%w: resolve target account: %v", interop.ErrNotFound, err)
		}
		author := model.Author{
			Protocol: model.ProtocolKnotia, ID: doc.ID, Handle: doc.Handle,
			DisplayName: doc.DisplayName, AvatarURL: doc.AvatarURL, Instance: instance,
		}
		if author.Handle == "" {
			author.Handle = parsed.Handle
		}
		return &target{Author: author}, nil
	case model.ProtocolActivityPub:
		profile, err := s.resolver.FetchProfile(ctx, raw)
		if err != nil {
			return nil, fmt.Errorf("%w: resolve target account: %v", interop.ErrNotFound, err)
		}
		author := model.Author{
			Protocol: model.ProtocolActivityPub, ID: profile.ID, Handle: profile.Handle,
			DisplayName: profile.DisplayName, AvatarURL: profile.AvatarURL, Instance: profile.Instance,
		}
		if author.Instance == "" {
			if u, perr := url.Parse(profile.ID); perr == nil {
				author.Instance = strings.ToLower(u.Hostname())
			}
		}
		return &target{Author: author, ActorURL: profile.ID}, nil
	default:
		return nil, fmt.Errorf("%w: migration target must be a KNOTIA or ActivityPub account", interop.ErrInvalidInput)
	}
}

// MoveAccount marks account as moved to target and transfers followers.
func (s *Service) MoveAccount(ctx context.Context, account *model.Account, targetRaw string) (*model.MigrationResult, error) {
	if account == nil {
		return nil, interop.ErrNotFound
	}
	if account.MovedAt != nil {
		return nil, fmt.Errorf("%w: account has already been moved", interop.ErrConflict)
	}
	tgt, err := s.resolveTarget(ctx, targetRaw)
	if err != nil {
		return nil, err
	}
	if tgt.Author.ID == "" || strings.EqualFold(tgt.Author.ID, account.ID) || strings.EqualFold(tgt.Author.Handle, account.Handle) {
		return nil, fmt.Errorf("%w: cannot move an account to itself", interop.ErrInvalidInput)
	}
	if tgt.LocalAccountID != "" {
		if targetAcct, err := s.store.GetAccount(tgt.LocalAccountID); err == nil && targetAcct.MovedAt != nil {
			return nil, fmt.Errorf("%w: target account has itself moved", interop.ErrInvalidInput)
		}
	}
	// Remote ActivityPub Move requires the successor actor to declare the old
	// actor in alsoKnownAs. Verify this before making any local changes so the
	// user gets actionable guidance.
	if tgt.LocalAccountID == "" && tgt.Author.Protocol == model.ProtocolActivityPub && tgt.ActorURL != "" && s.apub != nil {
		oldActor := s.apub.ActorURL(account)
		aliases, aliasErr := s.apub.ActorAliases(ctx, tgt.ActorURL)
		if aliasErr != nil {
			return nil, fmt.Errorf("%w: could not verify target ActivityPub actor alsoKnownAs; add %s to the target account's alsoKnownAs profile field and retry (%v)", interop.ErrInvalidInput, oldActor, aliasErr)
		}
		matched := false
		for _, alias := range aliases {
			if strings.EqualFold(strings.TrimRight(strings.TrimSpace(alias), "/"), strings.TrimRight(oldActor, "/")) {
				matched = true
				break
			}
		}
		if !matched {
			return nil, fmt.Errorf("%w: ActivityPub migration requires the target account to list this account's actor URL %s in its alsoKnownAs profile field before moving", interop.ErrInvalidInput, oldActor)
		}
	}
	now := s.clock().UTC()
	// Make the successor accept the old ActivityPub actor as an alias before
	// sending Move, so remote ActivityPub servers can validate alsoKnownAs.
	if tgt.LocalAccountID != "" && s.apub != nil {
		if oldActor := s.apub.ActorURL(account); oldActor != "" {
			if _, err := s.store.AddAccountAlias(tgt.LocalAccountID, oldActor); err != nil {
				return nil, err
			}
		}
	}
	// Deliver Move before redirecting local follow edges, since delivery looks
	// up remote followers of the old account.
	deliveries := make([]model.Delivery, 0)
	if s.knp != nil {
		deliveries = append(deliveries, s.knp.DeliverMove(ctx, account, tgt.Author)...)
	}
	if s.apub != nil && tgt.ActorURL != "" {
		deliveries = append(deliveries, s.apub.DeliverMove(ctx, account, tgt.ActorURL)...)
	}
	followersMoved := s.store.RedirectFollowee(account.ID, tgt.Author, now)
	mediaMoved := 0
	dmConversationsMoved := 0
	dmMessagesMoved := 0
	if tgt.LocalAccountID != "" {
		if targetAcct, err := s.store.GetAccount(tgt.LocalAccountID); err == nil {
			mediaMoved = s.store.TransferMediaOwnership(account.ID, tgt.LocalAccountID)
			dmConversationsMoved, dmMessagesMoved = s.store.TransferDMs(
				account.ID, tgt.LocalAccountID, model.AuthorFromAccount(targetAcct), now,
			)
		}
	}
	updated, err := s.store.SetAccountMoved(account.ID, tgt.LocalAccountID, tgt.Author.Handle, tgt.ActorURL, now)
	if err != nil {
		return nil, err
	}
	s.logger.Info("migration: account moved",
		"from", account.ID, "to", tgt.Author.ID, "followers_moved", followersMoved,
		"media_moved", mediaMoved, "dm_conversations_moved", dmConversationsMoved,
		"dm_messages_moved", dmMessagesMoved, "deliveries", len(deliveries))
	return &model.MigrationResult{
		Account: *updated, TargetHandle: tgt.Author.Handle, TargetAccountID: tgt.Author.ID,
		TargetActorURL: tgt.ActorURL, FollowersMoved: followersMoved,
		MediaMoved: mediaMoved, DMConversationsMoved: dmConversationsMoved,
		DMMessagesMoved: dmMessagesMoved, Deliveries: deliveries,
		MovedAt: now.Format(time.RFC3339),
	}, nil
}
