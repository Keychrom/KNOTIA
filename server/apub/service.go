package apub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// Service errors.
var (
	ErrInvalidActivity = errors.New("apub: invalid activity")
	ErrNotFound        = errors.New("apub: not found")
	ErrForbidden       = errors.New("apub: forbidden")
)

const (
	defaultTimeout         = 10 * time.Second
	maxResponseBody        = 2 << 20
	maxProcessedActivities = 2048
)

// Service implements ActivityPub federation for native KNOTIA accounts.
type Service struct {
	store       *store.Memory
	instanceURL string
	domain      string
	clock       func() time.Time
	logger      *slog.Logger
	client      *http.Client

	mu             sync.Mutex
	actors         map[string]*Actor
	processed      map[string]time.Time
	processedOrder []string
}

// NewService creates an ActivityPub federation service.
func NewService(st *store.Memory, instanceURL, domain string, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       st,
		instanceURL: strings.TrimRight(instanceURL, "/"),
		domain:      strings.ToLower(strings.TrimSpace(domain)),
		clock:       clock,
		logger:      logger,
		client:      &http.Client{Timeout: defaultTimeout},
		actors:      make(map[string]*Actor),
		processed:   make(map[string]time.Time),
	}
}

// ---- Actor URLs and keys ----

func (s *Service) actorURL(a *model.Account) string {
	return s.instanceURL + "/users/" + a.Username
}

func (s *Service) inboxURL(a *model.Account) string     { return s.actorURL(a) + "/inbox" }
func (s *Service) outboxURL(a *model.Account) string    { return s.actorURL(a) + "/outbox" }
func (s *Service) followersURL(a *model.Account) string { return s.actorURL(a) + "/followers" }
func (s *Service) followingURL(a *model.Account) string { return s.actorURL(a) + "/following" }
func (s *Service) keyID(a *model.Account) string        { return s.actorURL(a) + "#main-key" }
func (s *Service) objectURL(postID string) string       { return s.instanceURL + "/ap/objects/" + postID }

// EnsureActorKey returns the account's ActivityPub key pair, generating and
// persisting one on first use.
func (s *Service) EnsureActorKey(accountID string) (model.ActorKey, error) {
	key, err := s.store.GetActorKey(accountID)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return model.ActorKey{}, err
	}
	priv, pub, err := GenerateKeyPair()
	if err != nil {
		return model.ActorKey{}, err
	}
	key = model.ActorKey{PublicPEM: pub, PrivatePEM: priv}
	if err := s.store.SetActorKey(accountID, key); err != nil {
		return model.ActorKey{}, err
	}
	return key, nil
}

// ActorDocument builds the ActivityPub actor document for a local account.
func (s *Service) ActorDocument(a *model.Account) (*Actor, error) {
	key, err := s.EnsureActorKey(a.ID)
	if err != nil {
		return nil, err
	}
	actorURL := s.actorURL(a)
	doc := &Actor{
		Context:           []any{ASContext, SecurityContext},
		ID:                actorURL,
		Type:              "Person",
		PreferredUsername: a.Username,
		Name:              a.DisplayName,
		Summary:           a.Bio,
		URL:               actorURL,
		Inbox:             s.inboxURL(a),
		Outbox:            s.outboxURL(a),
		Followers:         s.followersURL(a),
		Following:         s.followingURL(a),
		PublicKey: &PublicKey{
			ID:           s.keyID(a),
			Owner:        actorURL,
			PublicKeyPEM: key.PublicPEM,
		},
	}
	if a.AvatarURL != "" {
		doc.Icon = &Image{Type: "Image", URL: a.AvatarURL}
	}
	return doc, nil
}

// ResolvePublicKey implements KeyResolver: keyId is "<actorURL>#main-key".
func (s *Service) ResolvePublicKey(ctx context.Context, keyID string) (string, error) {
	actorURL := keyID
	if i := strings.Index(actorURL, "#"); i >= 0 {
		actorURL = actorURL[:i]
	}
	actor, err := s.fetchActor(ctx, actorURL)
	if err != nil {
		return "", err
	}
	if actor.PublicKey == nil || actor.PublicKey.PublicKeyPEM == "" {
		return "", fmt.Errorf("apub: actor %s has no public key", actorURL)
	}
	return actor.PublicKey.PublicKeyPEM, nil
}

func (s *Service) fetchActor(ctx context.Context, actorURL string) (*Actor, error) {
	s.mu.Lock()
	if a, ok := s.actors[actorURL]; ok {
		s.mu.Unlock()
		return a, nil
	}
	s.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, actorURL, nil)
	if err != nil {
		return nil, fmt.Errorf("apub: invalid actor URL %q: %w", actorURL, err)
	}
	req.Header.Set("Accept", `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`)
	req.Header.Set("User-Agent", "KNOTIA/0.3")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apub: fetch actor %s: %w", actorURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("apub: fetch actor %s: status %d", actorURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if err != nil {
		return nil, err
	}
	var actor Actor
	if err := json.Unmarshal(data, &actor); err != nil {
		return nil, fmt.Errorf("apub: decode actor %s: %w", actorURL, err)
	}
	if actor.ID == "" {
		return nil, fmt.Errorf("apub: actor %s has no id", actorURL)
	}
	s.mu.Lock()
	s.actors[actorURL] = &actor
	s.actors[actor.ID] = &actor
	s.mu.Unlock()
	return &actor, nil
}

// ---- Outbound delivery ----

func (s *Service) remoteFollowers(accountID string) []model.Follow {
	all := s.store.ListFollowers(accountID)
	out := make([]model.Follow, 0, len(all))
	for _, f := range all {
		if f.Follower.Protocol == model.ProtocolActivityPub && f.Follower.LocalAccountID == "" && f.Follower.Instance != "" {
			out = append(out, f)
		}
	}
	return out
}

func (s *Service) noteForPost(account *model.Account, post model.Post) (Note, []string, []string) {
	actor := s.actorURL(account)
	var to, cc []string
	switch post.Visibility {
	case model.VisibilityUnlisted:
		to = []string{s.followersURL(account)}
		cc = []string{PublicCollection}
	case model.VisibilityFollowers:
		to = []string{s.followersURL(account)}
	default:
		to = []string{PublicCollection}
		cc = []string{s.followersURL(account)}
	}
	note := Note{
		ID:           s.objectURL(post.ID),
		Type:         "Note",
		AttributedTo: actor,
		Content:      escapeHTML(post.Content),
		Summary:      post.ContentWarning,
		Published:    post.CreatedAt.UTC().Format(time.RFC3339),
		To:           to,
		CC:           cc,
		URL:          s.objectURL(post.ID),
	}
	if post.InReplyTo != "" {
		if parent, err := s.store.GetPost(post.InReplyTo); err == nil {
			if parent.Source.Protocol == model.ProtocolActivityPub && parent.Source.SourceObjectID != "" {
				note.InReplyTo = parent.Source.SourceObjectID
			} else {
				note.InReplyTo = s.objectURL(parent.ID)
			}
		}
	}
	return note, to, cc
}

func (s *Service) createActivityForPost(account *model.Account, post model.Post) Activity {
	note, to, cc := s.noteForPost(account, post)
	raw, _ := json.Marshal(note)
	published := post.CreatedAt
	return Activity{
		Context:   []any{ASContext, SecurityContext},
		ID:        s.instanceURL + "/ap/activities/" + post.ID,
		Type:      "Create",
		Actor:     s.actorURL(account),
		Object:    raw,
		To:        to,
		CC:        cc,
		Published: &published,
	}
}

// DeliverPost sends a Create activity for a native post to remote ActivityPub
// followers. Non-representable visibilities are refused and recorded.
func (s *Service) DeliverPost(ctx context.Context, account *model.Account, post model.Post, replyTo *model.Post) []model.Delivery {
	now := s.clock()
	if post.Visibility != model.VisibilityPublic && post.Visibility != model.VisibilityUnlisted && post.Visibility != model.VisibilityFollowers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "create", Target: "ActivityPub", Status: model.DeliveryRefused,
			Reason:    fmt.Sprintf("ActivityPub federation does not forward %q visibility", post.Visibility),
			CreatedAt: now,
		}
		s.store.AddDelivery(d)
		return []model.Delivery{d}
	}
	followers := s.remoteFollowers(account.ID)
	if len(followers) == 0 {
		return nil
	}
	activity := s.createActivityForPost(account, post)
	deliveries := make([]model.Delivery, 0, len(followers))
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "create", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
		}
		remote, err := s.fetchActor(ctx, f.Follower.ID)
		if err != nil || remote.Inbox == "" {
			d.Status = model.DeliveryFailed
			if err != nil {
				d.Reason = err.Error()
			} else {
				d.Reason = "remote actor has no inbox"
			}
		} else if err := s.deliverActivity(ctx, account, remote.Inbox, activity); err != nil {
			d.Status = model.DeliveryFailed
			d.Reason = err.Error()
		} else {
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = activity.ID
		}
		s.store.AddDelivery(d)
		deliveries = append(deliveries, d)
	}
	return deliveries
}

// DeliverDelete sends a Delete activity to remote ActivityPub followers.
func (s *Service) DeliverDelete(ctx context.Context, account *model.Account, post model.Post) []model.Delivery {
	followers := s.remoteFollowers(account.ID)
	if len(followers) == 0 {
		return nil
	}
	now := s.clock()
	raw, _ := json.Marshal(s.objectURL(post.ID))
	activity := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/delete/" + post.ID,
		Type:    "Delete",
		Actor:   s.actorURL(account),
		Object:  raw,
		To:      []string{s.followersURL(account)},
	}
	deliveries := make([]model.Delivery, 0, len(followers))
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "delete", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
		}
		remote, err := s.fetchActor(ctx, f.Follower.ID)
		if err != nil || remote.Inbox == "" {
			d.Status = model.DeliveryFailed
			if err != nil {
				d.Reason = err.Error()
			} else {
				d.Reason = "remote actor has no inbox"
			}
		} else if err := s.deliverActivity(ctx, account, remote.Inbox, activity); err != nil {
			d.Status = model.DeliveryFailed
			d.Reason = err.Error()
		} else {
			d.Status = model.DeliveryDelivered
			d.RemoteObjectID = activity.ID
		}
		s.store.AddDelivery(d)
		deliveries = append(deliveries, d)
	}
	return deliveries
}

func (s *Service) deliverActivity(ctx context.Context, account *model.Account, inboxURL string, activity Activity) error {
	key, err := s.EnsureActorKey(account.ID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(activity)
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, inboxURL, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/activity+json")
		req.Header.Set("Accept", "application/activity+json")
		req.Header.Set("User-Agent", "KNOTIA/0.3")
		if err := SignRequest(req, body, s.keyID(account), key.PrivatePEM, s.clock()); err != nil {
			return err
		}
		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("apub: POST %s: %w", inboxURL, err)
		} else {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
			lastErr = fmt.Errorf("apub: POST %s: status %d: %s", inboxURL, resp.StatusCode, strings.TrimSpace(string(msg)))
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return lastErr
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(120 * time.Millisecond):
		}
	}
	return lastErr
}

// ---- Inbound application ----

func (s *Service) apply(ctx context.Context, act *Activity, remote *Actor) error {
	switch act.Type {
	case "Follow":
		return s.applyFollow(ctx, act, remote)
	case "Undo":
		return s.applyUndo(act, remote)
	case "Accept", "Reject":
		return nil
	case "Create":
		return s.applyCreate(ctx, act, remote)
	case "Update":
		return s.applyUpdate(act, remote)
	case "Delete":
		return s.applyDelete(act, remote)
	case "Like", "Announce", "EmojiReact":
		return s.applyReaction(act, remote)
	default:
		return nil
	}
}

func (s *Service) remoteAuthor(remote *Actor) model.Author {
	host := HostFromURL(remote.ID)
	handle := ""
	if remote.PreferredUsername != "" {
		handle = "@" + remote.PreferredUsername + "@" + host
	}
	display := remote.Name
	if display == "" {
		display = remote.PreferredUsername
	}
	avatar := ""
	if remote.Icon != nil {
		avatar = remote.Icon.URL
	}
	return model.Author{
		Protocol:    model.ProtocolActivityPub,
		ID:          remote.ID,
		Handle:      handle,
		DisplayName: display,
		AvatarURL:   avatar,
		Instance:    host,
	}
}

func (s *Service) localAccountFromActorURL(actorURL string) *model.Account {
	prefix := s.instanceURL + "/users/"
	if !strings.HasPrefix(actorURL, prefix) {
		return nil
	}
	username := strings.Trim(strings.TrimPrefix(actorURL, prefix), "/")
	if username == "" || strings.Contains(username, "/") {
		return nil
	}
	account, err := s.store.GetAccountByUsername(username)
	if err != nil || s.actorURL(account) != actorURL {
		return nil
	}
	return account
}

func (s *Service) localPostIDFromObjectURL(objectURL string) (string, bool) {
	prefix := s.instanceURL + "/ap/objects/"
	if !strings.HasPrefix(objectURL, prefix) {
		return "", false
	}
	id := strings.TrimPrefix(objectURL, prefix)
	if id == "" {
		return "", false
	}
	return id, true
}

func (s *Service) applyFollow(ctx context.Context, act *Activity, remote *Actor) error {
	targetID := ObjectID(act.Object)
	local := s.localAccountFromActorURL(targetID)
	if local == nil {
		return nil
	}
	now := s.clock()
	follower := s.remoteAuthor(remote)
	rec := model.Follow{
		ID:        model.NewID("follow"),
		Follower:  follower,
		Followee:  model.AuthorFromAccount(local),
		Protocol:  model.ProtocolActivityPub,
		CreatedAt: now,
	}
	_, created := s.store.AddFollow(&rec)
	if created {
		s.store.AddNotification(&model.Notification{
			ID: model.NewID("notif"), AccountID: local.ID, Type: model.NotificationFollow,
			Actor: follower, Summary: "followed you", CreatedAt: now,
		})
	}

	inner, _ := json.Marshal(map[string]any{
		"id": act.ID, "type": "Follow", "actor": act.Actor, "object": targetID,
	})
	accept := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/accept/" + model.RandomToken(8),
		Type:    "Accept",
		Actor:   s.actorURL(local),
		Object:  inner,
		To:      []string{act.Actor},
	}
	d := model.Delivery{
		ID: model.NewID("delivery"), AccountID: local.ID, Protocol: model.ProtocolActivityPub,
		Capability: "accept", Target: HostFromURL(act.Actor), CreatedAt: now,
	}
	if remote.Inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
	} else if err := s.deliverActivity(ctx, local, remote.Inbox, accept); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.logger.Warn("apub: accept delivery failed", "actor", act.Actor, "err", err)
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = accept.ID
	}
	s.store.AddDelivery(d)
	return nil
}

func (s *Service) applyUndo(act *Activity, remote *Actor) error {
	refType := ObjectString(act.Object, "type")
	if refType == "" || refType == "Follow" {
		for _, account := range s.store.ListAccounts() {
			if s.store.IsFollowing(remote.ID, account.ID) {
				s.store.RemoveFollow(remote.ID, account.ID)
			}
		}
	}
	return nil
}

func (s *Service) applyCreate(ctx context.Context, act *Activity, remote *Actor) error {
	var note Note
	if err := json.Unmarshal(act.Object, &note); err != nil {
		return fmt.Errorf("%w: create object is not a note", ErrInvalidActivity)
	}
	if note.ID == "" {
		return fmt.Errorf("%w: note has no id", ErrInvalidActivity)
	}
	if note.AttributedTo != "" && note.AttributedTo != act.Actor {
		return fmt.Errorf("%w: note author does not match activity actor", ErrInvalidActivity)
	}
	canonicalID := interop.CanonicalRemoteID(model.ProtocolActivityPub, note.ID)
	if _, err := s.store.GetPost(canonicalID); err == nil {
		return nil
	}
	now := s.clock()
	createdAt := now
	if t, err := time.Parse(time.RFC3339, note.Published); err == nil {
		createdAt = t
	} else if act.Published != nil && !act.Published.IsZero() {
		createdAt = *act.Published
	}
	allTo := append(append([]string{}, note.To...), act.To...)
	allCC := append(append([]string{}, note.CC...), act.CC...)
	visibility := model.VisibilityFollowers
	if containsString(allTo, PublicCollection) {
		visibility = model.VisibilityPublic
	} else if containsString(allCC, PublicCollection) {
		visibility = model.VisibilityUnlisted
	}
	author := s.remoteAuthor(remote)
	post := model.Post{
		ID:             canonicalID,
		Author:         author,
		Content:        stripHTML(note.Content),
		ContentWarning: note.Summary,
		Visibility:     visibility,
		CreatedAt:      createdAt,
		Source: model.Source{
			Protocol:           model.ProtocolActivityPub,
			CanonicalObjectID:  canonicalID,
			SourceObjectID:     note.ID,
			SourceAuthorID:     author.ID,
			SourceInstance:     author.Instance,
			OriginalTimestamp:  createdAt,
			ReceivedTimestamp:  now,
			SignatureReference: "http-signature",
		},
	}
	if note.InReplyTo != "" {
		if localID, ok := s.localPostIDFromObjectURL(note.InReplyTo); ok {
			post.InReplyTo = localID
		} else {
			post.InReplyTo = interop.CanonicalRemoteID(model.ProtocolActivityPub, note.InReplyTo)
		}
	}
	if err := s.store.CreatePost(&post); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil
		}
		return err
	}
	if post.InReplyTo != "" {
		if parent, err := s.store.GetPost(post.InReplyTo); err == nil && parent.Author.LocalAccountID != "" {
			s.store.AddNotification(&model.Notification{
				ID: model.NewID("notif"), AccountID: parent.Author.LocalAccountID, Type: model.NotificationReply,
				PostID: post.ID, Actor: author, Summary: "replied to your post", CreatedAt: now,
			})
		}
	}
	return nil
}

func (s *Service) applyUpdate(act *Activity, remote *Actor) error {
	var note Note
	if err := json.Unmarshal(act.Object, &note); err != nil || note.ID == "" {
		return fmt.Errorf("%w: update object is not a note", ErrInvalidActivity)
	}
	canonicalID := interop.CanonicalRemoteID(model.ProtocolActivityPub, note.ID)
	existing, err := s.store.GetPost(canonicalID)
	if err != nil {
		return nil
	}
	if existing.Author.ID != act.Actor {
		return ErrForbidden
	}
	now := s.clock()
	existing.Content = stripHTML(note.Content)
	existing.ContentWarning = note.Summary
	existing.UpdatedAt = &now
	existing.Edited = true
	return s.store.SavePost(existing)
}

func (s *Service) applyDelete(act *Activity, remote *Actor) error {
	objectID := ObjectID(act.Object)
	if objectID == "" {
		return nil
	}
	existing, err := s.store.GetPost(interop.CanonicalRemoteID(model.ProtocolActivityPub, objectID))
	if err != nil {
		return nil
	}
	if existing.Author.ID != act.Actor {
		return ErrForbidden
	}
	if existing.Deleted {
		return nil
	}
	now := s.clock()
	existing.Deleted = true
	existing.DeletedAt = &now
	return s.store.SavePost(existing)
}

func (s *Service) applyReaction(act *Activity, remote *Actor) error {
	objectID := ObjectID(act.Object)
	if objectID == "" {
		return nil
	}
	var (
		post *model.Post
		err  error
	)
	if localID, ok := s.localPostIDFromObjectURL(objectID); ok {
		post, err = s.store.GetPost(localID)
	} else {
		post, err = s.store.GetPost(interop.CanonicalRemoteID(model.ProtocolActivityPub, objectID))
	}
	if err != nil || post.Deleted {
		return nil
	}
	var kind, emoji string
	switch act.Type {
	case "Like":
		kind = model.ReactionKindLike
	case "Announce":
		kind = model.ReactionKindRepost
	case "EmojiReact":
		kind = model.ReactionKindEmoji
		emoji = strings.TrimSpace(act.Content)
		if emoji == "" {
			emoji = strings.TrimSpace(ObjectString(act.Object, "content"))
		}
		if emoji == "" {
			emoji = strings.TrimSpace(ObjectString(act.Object, "emoji"))
		}
		if emoji == "" {
			return nil
		}
	}
	now := s.clock()
	actor := s.remoteAuthor(remote)
	originalKind := kind
	if emoji != "" {
		originalKind = kind + ":" + emoji
	}
	rec := model.Reaction{
		ID: model.NewID("reaction"), PostID: post.ID, Actor: actor, Kind: kind, Emoji: emoji,
		OriginalKind: originalKind, Protocol: model.ProtocolActivityPub, SourceObjectID: act.ID, CreatedAt: now,
	}
	if _, created := s.store.AddReaction(&rec); created && post.Author.LocalAccountID != "" {
		notifType := model.NotificationLike
		summary := "liked your post"
		switch kind {
		case model.ReactionKindEmoji:
			notifType = model.NotificationReaction
			summary = "reacted " + emoji + " to your post"
		case model.ReactionKindRepost:
			notifType = model.NotificationRepost
			summary = "reposted your post"
		}
		s.store.AddNotification(&model.Notification{
			ID: model.NewID("notif"), AccountID: post.Author.LocalAccountID, Type: notifType,
			PostID: post.ID, Actor: actor, Summary: summary, CreatedAt: now,
		})
	}
	return nil
}

func (s *Service) alreadyProcessed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.processed[id]
	return ok
}

func (s *Service) markProcessed(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.processed[id]; exists {
		return
	}
	s.processed[id] = s.clock()
	s.processedOrder = append(s.processedOrder, id)
	if len(s.processedOrder) > maxProcessedActivities {
		drop := len(s.processedOrder) - maxProcessedActivities
		for _, old := range s.processedOrder[:drop] {
			delete(s.processed, old)
		}
		s.processedOrder = append([]string(nil), s.processedOrder[drop:]...)
	}
}
