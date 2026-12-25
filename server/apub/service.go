package apub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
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
	actorCacheTTL          = 10 * time.Minute
	maxMediaBytes          = 10 << 20
)

type actorCacheEntry struct {
	actor     *Actor
	fetchedAt time.Time
}

// Service implements ActivityPub federation for native KNOTIA accounts.
type Service struct {
	store       *store.Memory
	instanceURL string
	domain      string
	clock       func() time.Time
	logger      *slog.Logger
	client      *http.Client
	mediaClient *http.Client

	mu              sync.Mutex
	actors          map[string]actorCacheEntry
	processed       map[string]time.Time
	processedOrder  []string
	allowLocalMedia bool

	retryMu      sync.Mutex
	retryQueue   []*apRetryJob
	retryBackoff []time.Duration
	retryTick    time.Duration

	relayMu   sync.Mutex
	relaySubs map[string]*relaySubscription
}

type relaySubscription struct {
	relayID   string
	actorID   string
	inbox     string
	followID  string
	accountID string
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
		store:        st,
		instanceURL:  strings.TrimRight(instanceURL, "/"),
		domain:       strings.ToLower(strings.TrimSpace(domain)),
		clock:        clock,
		logger:       logger,
		client:       &http.Client{Timeout: defaultTimeout},
		mediaClient:  &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		actors:       make(map[string]actorCacheEntry),
		processed:    make(map[string]time.Time),
		retryQueue:   loadAPRetryJobs(st),
		retryBackoff: append([]time.Duration(nil), defaultAPRetryBackoff...),
		retryTick:    15 * time.Second,
		relaySubs:    make(map[string]*relaySubscription),
	}
}

// SetAllowLocalMedia allows the media proxy to fetch loopback/private hosts.
// Only for tests and local development; never enable on a public instance.
func (s *Service) SetAllowLocalMedia(v bool) {
	s.mu.Lock()
	s.allowLocalMedia = v
	s.mu.Unlock()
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

// absoluteURL resolves an instance-relative URL (such as /media/{id}) against
// the public instance URL. Absolute URLs are returned unchanged.
func (s *Service) absoluteURL(raw string) string {
	if strings.HasPrefix(raw, "/") {
		return s.instanceURL + raw
	}
	return raw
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
		MovedTo:     a.MovedToActorURL,
		AlsoKnownAs: append([]string(nil), a.AlsoKnownAs...),
	}
	if a.AvatarURL != "" {
		doc.Icon = &Image{Type: "Image", URL: s.absoluteURL(a.AvatarURL)}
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
	now := s.clock()
	s.mu.Lock()
	if entry, ok := s.actors[actorURL]; ok && now.Sub(entry.fetchedAt) < actorCacheTTL {
		s.mu.Unlock()
		return entry.actor, nil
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
	entry := actorCacheEntry{actor: &actor, fetchedAt: now}
	s.mu.Lock()
	s.actors[actorURL] = entry
	s.actors[actor.ID] = entry
	s.mu.Unlock()
	return &actor, nil
}

// preferredInbox returns the shared inbox when advertised, else the actor inbox.
func preferredInbox(actor *Actor) string {
	if actor == nil {
		return ""
	}
	if actor.Endpoints != nil && actor.Endpoints.SharedInbox != "" {
		return actor.Endpoints.SharedInbox
	}
	return actor.Inbox
}

// resolveActorURL maps a handle (@user@host / acct:user@host) to an actor URL
// through WebFinger, or returns an absolute URL unchanged.
func (s *Service) resolveActorURL(ctx context.Context, identifier string) (string, error) {
	identifier = strings.TrimSpace(identifier)
	if strings.HasPrefix(identifier, "http://") || strings.HasPrefix(identifier, "https://") {
		return identifier, nil
	}
	identifier = strings.TrimPrefix(identifier, "acct:")
	identifier = strings.TrimPrefix(identifier, "@")
	parts := strings.Split(identifier, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("%w: malformed handle %q", ErrInvalidActivity, identifier)
	}
	user, host := parts[0], strings.ToLower(parts[1])
	scheme := "https"
	if h := host; net.ParseIP(strings.Trim(h, "[]")) != nil {
		if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
			scheme = "http"
		}
	} else if host == "localhost" || strings.HasPrefix(host, "localhost:") || strings.HasPrefix(host, "127.0.0.1") {
		scheme = "http"
	}
	endpoint := scheme + "://" + host + "/.well-known/webfinger?resource=" + url.QueryEscape("acct:"+user+"@"+host)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/jrd+json, application/json")
	req.Header.Set("User-Agent", "KNOTIA/0.3")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("apub: webfinger %s@%s: %w", user, host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("apub: webfinger %s@%s: status %d", user, host, resp.StatusCode)
	}
	var doc WebFingerDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBody)).Decode(&doc); err != nil {
		return "", fmt.Errorf("apub: decode webfinger: %w", err)
	}
	for _, l := range doc.Links {
		if l.Rel == "self" && strings.Contains(l.Type, "activity") && l.Href != "" {
			return l.Href, nil
		}
	}
	for _, l := range doc.Links {
		if l.Rel == "self" && l.Href != "" {
			return l.Href, nil
		}
	}
	return "", fmt.Errorf("apub: no actor link in webfinger for %s@%s", user, host)
}

// FollowRemote resolves an external ActivityPub actor and sends a signed
// Follow activity to its inbox.
func (s *Service) FollowRemote(ctx context.Context, account *model.Account, identifier string) (*model.Follow, *model.Delivery, error) {
	now := s.clock()
	actorURL, err := s.resolveActorURL(ctx, identifier)
	if err != nil {
		return nil, nil, err
	}
	remote, err := s.fetchActor(ctx, actorURL)
	if err != nil {
		return nil, nil, err
	}
	if host := HostFromURL(remote.ID); host != "" && !s.store.IsInstanceAllowed(host) {
		return nil, nil, fmt.Errorf("apub: federation with %s is disabled by policy", host)
	}
	followee := s.remoteAuthor(remote)
	followee.Handle = strings.TrimPrefix(followee.Handle, "")
	followActivity := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/follow/" + model.RandomToken(8),
		Type:    "Follow",
		Actor:   s.actorURL(account),
		Object:  rawString(remote.ID),
		To:      []string{remote.ID},
	}
	d := &model.Delivery{
		ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
		Capability: "follow", Target: HostFromURL(remote.ID), CreatedAt: now,
	}
	inbox := preferredInbox(remote)
	if inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
		s.store.AddDelivery(*d)
		return nil, d, fmt.Errorf("apub: remote actor %s has no inbox", remote.ID)
	}
	if err := s.deliverActivity(ctx, account, inbox, followActivity); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.recordDelivery(account.ID, inbox, followActivity, d)
		return nil, d, err
	}
	d.Status = model.DeliveryDelivered
	d.RemoteObjectID = followActivity.ID
	s.store.AddDelivery(*d)
	rec := model.Follow{
		ID:        model.NewID("follow"),
		Follower:  model.AuthorFromAccount(account),
		Followee:  followee,
		Protocol:  model.ProtocolActivityPub,
		CreatedAt: now,
	}
	stored, _ := s.store.AddFollow(&rec)
	return stored, d, nil
}

// DeliverReply sends a signed Create{Note} reply to a remote ActivityPub post's
// author inbox.
func (s *Service) DeliverReply(ctx context.Context, account *model.Account, post model.Post, target model.Post) *model.Delivery {
	now := s.clock()
	d := &model.Delivery{
		ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
		Capability: "reply", Target: HostFromURL(target.Author.ID), CreatedAt: now,
	}
	if !s.store.IsInstanceAllowed(HostFromURL(target.Author.ID)) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}
	if post.Visibility == model.VisibilityMentioned || post.Visibility == model.VisibilityPrivate {
		d.Status = model.DeliveryRefused
		d.Reason = fmt.Sprintf("ActivityPub federation does not forward %q visibility", post.Visibility)
		s.store.AddDelivery(*d)
		return d
	}
	remote, err := s.fetchActor(ctx, target.Author.ID)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	note, to, cc := s.noteForPost(account, post)
	note.InReplyTo = target.Source.SourceObjectID
	if note.InReplyTo == "" {
		note.InReplyTo = target.ID
	}
	if target.Visibility == model.VisibilityPublic || target.Visibility == model.VisibilityUnlisted {
		// Public thread: address the replied-to author explicitly.
		to = append([]string{target.Author.ID}, to...)
	} else {
		to = append(to, target.Author.ID)
	}
	note.To, note.CC = dedupeStrings(to), dedupeStrings(cc)
	raw, _ := json.Marshal(note)
	activity := Activity{
		Context: []any{ASContext, SecurityContext}, ID: s.instanceURL + "/ap/activities/" + post.ID,
		Type: "Create", Actor: s.actorURL(account), Object: raw, To: note.To, CC: note.CC,
	}
	inbox := preferredInbox(remote)
	if inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
		s.store.AddDelivery(*d)
		return d
	}
	if err := s.deliverActivity(ctx, account, inbox, activity); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = activity.ID
	}
	s.recordDelivery(account.ID, inbox, activity, d)
	return d
}

// DeliverReaction sends Like / EmojiReact / Announce for a remote ActivityPub
// post to its author's inbox.
func (s *Service) DeliverReaction(ctx context.Context, account *model.Account, target model.Post, kind, emoji string) *model.Delivery {
	now := s.clock()
	capability := "like"
	activityType := "Like"
	switch kind {
	case model.ReactionKindEmoji:
		capability, activityType = "emoji_react", "EmojiReact"
	case model.ReactionKindRepost:
		capability, activityType = "announce", "Announce"
	}
	objectID := target.Source.SourceObjectID
	if objectID == "" {
		objectID = target.ID
	}
	d := &model.Delivery{
		ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
		Capability: capability, Target: HostFromURL(target.Author.ID), CreatedAt: now,
	}
	if !s.store.IsInstanceAllowed(HostFromURL(target.Author.ID)) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}
	remote, err := s.fetchActor(ctx, target.Author.ID)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	raw, _ := json.Marshal(objectID)
	activity := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/" + capability + "/" + model.RandomToken(8),
		Type:    activityType,
		Actor:   s.actorURL(account),
		Object:  raw,
		To:      []string{target.Author.ID},
	}
	if kind == model.ReactionKindEmoji {
		activity.Content = emoji
		activity.Tag = s.reactionEmojiTag(emoji)
	}
	inbox := preferredInbox(remote)
	if inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
		s.store.AddDelivery(*d)
		return d
	}
	if err := s.deliverActivity(ctx, account, inbox, activity); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = activity.ID
	}
	s.recordDelivery(account.ID, inbox, activity, d)
	return d
}

// DeliverReactionUndo sends an Undo activity retracting a Like, EmojiReact or
// Announce previously delivered to a remote ActivityPub inbox.
func (s *Service) DeliverReactionUndo(ctx context.Context, account *model.Account, target model.Post, kind, emoji, activityID string) *model.Delivery {
	now := s.clock()
	innerType := "Like"
	capability := "unlike"
	switch kind {
	case model.ReactionKindEmoji:
		innerType = "EmojiReact"
		capability = "undo_emoji_react"
	case model.ReactionKindRepost:
		innerType = "Announce"
		capability = "undo_announce"
	}
	objectID := target.Source.SourceObjectID
	if objectID == "" {
		objectID = target.ID
	}
	d := &model.Delivery{
		ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
		Capability: capability, Target: HostFromURL(target.Author.ID), CreatedAt: now,
	}
	if !s.store.IsInstanceAllowed(HostFromURL(target.Author.ID)) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}
	remote, err := s.fetchActor(ctx, target.Author.ID)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	innerID := strings.TrimSpace(activityID)
	if innerID == "" {
		innerID = s.instanceURL + "/ap/activities/" + innerType + "/" + model.RandomToken(8)
	}
	rawObject, _ := json.Marshal(objectID)
	inner := Activity{
		ID:     innerID,
		Type:   innerType,
		Actor:  s.actorURL(account),
		Object: rawObject,
	}
	if kind == model.ReactionKindEmoji {
		inner.Content = emoji
		inner.Tag = s.reactionEmojiTag(emoji)
	}
	rawInner, _ := json.Marshal(inner)
	activity := Activity{
		Context: []any{ASContext, SecurityContext},
		ID:      s.instanceURL + "/ap/activities/undo/" + model.RandomToken(8),
		Type:    "Undo",
		Actor:   s.actorURL(account),
		Object:  rawInner,
		To:      []string{target.Author.ID},
	}
	inbox := preferredInbox(remote)
	if inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
		s.store.AddDelivery(*d)
		return d
	}
	if err := s.deliverActivity(ctx, account, inbox, activity); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = activity.ID
	}
	s.recordDelivery(account.ID, inbox, activity, d)
	return d
}

func rawString(v string) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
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
		Tag:          s.outgoingEmojiTags(post.Content),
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
	for _, att := range post.Attachments {
		if att.URL == "" {
			continue
		}
		note.Attachment = append(note.Attachment, NoteAttachment{
			Type: "Document", URL: MediaURL(s.absoluteURL(att.URL)), MediaType: att.MediaType,
			Name: att.Description, Width: att.Width, Height: att.Height,
		})
	}
	if post.Poll != nil && len(post.Poll.Options) > 0 {
		note.Type = "Question"
		options := make([]QuestionOption, 0, len(post.Poll.Options))
		for _, opt := range post.Poll.Options {
			options = append(options, QuestionOption{
				Type:    "Note",
				Name:    opt.Text,
				Replies: &QuestionReplies{Type: "Collection", TotalItems: opt.Votes},
			})
		}
		if post.Poll.Multiple {
			note.AnyOf = options
		} else {
			note.OneOf = options
		}
		if post.Poll.ExpiresAt != nil {
			note.EndTime = post.Poll.ExpiresAt.UTC().Format(time.RFC3339)
		}
	}
	if post.QuotedPostID != "" {
		if target, err := s.store.GetPost(post.QuotedPostID); err == nil && !target.Deleted {
			quoteURL := ""
			if target.Source.Protocol == model.ProtocolActivityPub && target.Source.SourceObjectID != "" {
				quoteURL = target.Source.SourceObjectID
			} else {
				quoteURL = s.objectURL(target.ID)
			}
			if raw, err := json.Marshal(quoteURL); err == nil {
				note.Quote = raw
			}
		}
	}
	return note, to, cc
}

// proxyMediaURL wraps a remote media URL in the local media proxy so clients
// do not contact remote hosts directly.
func (s *Service) proxyMediaURL(raw string) string {
	return s.instanceURL + "/ap/media?url=" + url.QueryEscape(raw)
}

var customEmojiTokenPattern = regexp.MustCompile(`:([A-Za-z0-9_+-]{1,32}):`)

func makeEmojiTag(name, iconURL string) ActivityTag {
	return ActivityTag{
		Type: "Emoji",
		Name: name,
		Icon: &struct {
			URL string `json:"url"`
		}{URL: iconURL},
	}
}

// outgoingEmojiTags returns ActivityPub Emoji tags for enabled catalog
// shortcodes referenced in text.
func (s *Service) outgoingEmojiTags(text string) []ActivityTag {
	seen := map[string]bool{}
	var tags []ActivityTag
	for _, m := range customEmojiTokenPattern.FindAllStringSubmatch(text, -1) {
		code := strings.ToLower(m[1])
		if seen[code] {
			continue
		}
		entry, err := s.store.GetCustomEmoji(code)
		if err != nil || !entry.Enabled {
			continue
		}
		seen[code] = true
		tags = append(tags, makeEmojiTag(":"+entry.Shortcode+":", s.absoluteURL(entry.URL)))
	}
	return tags
}

// reactionEmojiTag resolves a custom emoji token/shortcode to an Emoji tag.
func (s *Service) reactionEmojiTag(emoji string) []ActivityTag {
	code := strings.ToLower(strings.Trim(strings.TrimSpace(emoji), ":"))
	if code == "" {
		return nil
	}
	entry, err := s.store.GetCustomEmoji(code)
	if err != nil || !entry.Enabled {
		return nil
	}
	return []ActivityTag{makeEmojiTag(":"+entry.Shortcode+":", s.absoluteURL(entry.URL))}
}

func emojiURLsFromTags(tags []ActivityTag) map[string]string {
	var out map[string]string
	for _, tag := range tags {
		if tag.Icon == nil {
			continue
		}
		iconURL := strings.TrimSpace(tag.Icon.URL)
		name := strings.ToLower(strings.Trim(strings.TrimSpace(tag.Name), ":"))
		if iconURL == "" || name == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = iconURL
	}
	return out
}

func (s *Service) inboundEmojiURLs(tags []ActivityTag) map[string]string {
	raw := emojiURLsFromTags(tags)
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for code, iconURL := range raw {
		if strings.HasPrefix(iconURL, "http://") || strings.HasPrefix(iconURL, "https://") {
			out[code] = s.proxyMediaURL(iconURL)
		} else if strings.HasPrefix(iconURL, "/") {
			out[code] = iconURL
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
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
	activity := s.createActivityForPost(account, post)
	deliveries := make([]model.Delivery, 0, len(followers))
	seenInbox := make(map[string]bool)
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "create", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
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
	if post.Visibility == model.VisibilityPublic {
		deliveries = append(deliveries, s.deliverToRelays(ctx, account, activity, "create", now)...)
	}
	return deliveries
}

// DeliverUpdate sends an Update activity with the edited Note to remote
// ActivityPub followers.
func (s *Service) DeliverUpdate(ctx context.Context, account *model.Account, post model.Post) []model.Delivery {
	now := s.clock()
	if post.Visibility != model.VisibilityPublic && post.Visibility != model.VisibilityUnlisted && post.Visibility != model.VisibilityFollowers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "update", Target: "ActivityPub", Status: model.DeliveryRefused,
			Reason:    fmt.Sprintf("ActivityPub federation does not forward %q visibility", post.Visibility),
			CreatedAt: now,
		}
		s.store.AddDelivery(d)
		return []model.Delivery{d}
	}
	followers := s.remoteFollowers(account.ID)
	activity := s.createActivityForPost(account, post)
	activity.Type = "Update"
	activity.ID = s.instanceURL + "/ap/activities/update/" + post.ID
	updated := post.CreatedAt
	if post.UpdatedAt != nil {
		updated = *post.UpdatedAt
	}
	activity.Published = &updated
	deliveries := make([]model.Delivery, 0, len(followers))
	seenInbox := make(map[string]bool)
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "update", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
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
	if post.Visibility == model.VisibilityPublic {
		deliveries = append(deliveries, s.deliverToRelays(ctx, account, activity, "update", now)...)
	}
	return deliveries
}

// DeliverDelete sends a Delete activity to remote ActivityPub followers.
func (s *Service) DeliverDelete(ctx context.Context, account *model.Account, post model.Post) []model.Delivery {
	followers := s.remoteFollowers(account.ID)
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
	seenInbox := make(map[string]bool)
	for _, f := range followers {
		d := model.Delivery{
			ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolActivityPub,
			Capability: "delete", Target: HostFromURL(f.Follower.ID), CreatedAt: now,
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
	if post.Visibility == model.VisibilityPublic {
		deliveries = append(deliveries, s.deliverToRelays(ctx, account, activity, "delete", now)...)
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
	case "Move":
		return s.applyMove(ctx, act, remote)
	default:
		return nil
	}
}

// ActorAliases fetches the remote actor document and returns its
// alsoKnownAs alias URLs (used to verify ActivityPub Move prerequisites).
func (s *Service) ActorAliases(ctx context.Context, actorURL string) ([]string, error) {
	actor, err := s.fetchActor(ctx, strings.TrimSpace(actorURL))
	if err != nil {
		return nil, err
	}
	return append([]string(nil), actor.AlsoKnownAs...), nil
}

// ActorURL returns the canonical ActivityPub actor URL for a local account.
func (s *Service) ActorURL(a *model.Account) string {
	if a == nil {
		return ""
	}
	return s.actorURL(a)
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
	inbox := preferredInbox(remote)
	if inbox == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "remote actor has no inbox"
	} else if err := s.deliverActivity(ctx, local, inbox, accept); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.logger.Warn("apub: accept delivery failed", "actor", act.Actor, "err", err)
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = accept.ID
	}
	s.recordDelivery(local.ID, inbox, accept, &d)
	return nil
}

func (s *Service) applyUndo(act *Activity, remote *Actor) error {
	refType := ObjectString(act.Object, "type")
	if refType == "Like" || refType == "EmojiReact" || refType == "Announce" {
		return s.applyUndoReaction(act, remote)
	}
	// Object may be a bare activity IRI (for example an Undo of a Misskey Like).
	if refType == "" {
		if objectID := ObjectID(act.Object); objectID != "" {
			if rec := s.store.RemoveReactionBySourceIDAndActor(objectID, remote.ID); rec != nil {
				return nil
			}
		}
	}
	if refType == "" || refType == "Follow" {
		for _, account := range s.store.ListAccounts() {
			if s.store.IsFollowing(remote.ID, account.ID) {
				s.store.RemoveFollowAt(remote.ID, account.ID, s.clock())
			}
		}
	}
	return nil
}

func (s *Service) applyUndoReaction(act *Activity, remote *Actor) error {
	innerType := ObjectString(act.Object, "type")
	innerID := ObjectString(act.Object, "id")
	if innerID != "" {
		if rec := s.store.RemoveReactionBySourceIDAndActor(innerID, remote.ID); rec != nil {
			return nil
		}
	}
	postURL := ObjectString(act.Object, "object")
	if postURL == "" {
		return nil
	}
	var (
		post *model.Post
		err  error
	)
	if localID, ok := s.localPostIDFromObjectURL(postURL); ok {
		post, err = s.store.GetPost(localID)
	} else {
		post, err = s.store.GetPost(interop.CanonicalRemoteID(model.ProtocolActivityPub, postURL))
	}
	if err != nil || post.Deleted {
		return nil
	}
	innerContent := ObjectString(act.Object, "content")
	if innerContent == "" {
		innerContent = ObjectString(act.Object, "_misskey_reaction")
	}
	var kind, emoji string
	switch innerType {
	case "Like":
		if strings.TrimSpace(innerContent) != "" && strings.TrimSpace(innerContent) != "+" {
			kind, emoji = model.ReactionKindEmoji, strings.TrimSpace(innerContent)
		} else {
			kind = model.ReactionKindLike
		}
	case "EmojiReact":
		kind, emoji = model.ReactionKindEmoji, strings.TrimSpace(innerContent)
	case "Announce":
		kind = model.ReactionKindRepost
	default:
		return nil
	}
	s.store.RemoveReactionMatching(post.ID, remote.ID, kind, emoji)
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
	if quoteRef := ObjectID(note.Quote); quoteRef != "" {
		if localID, ok := s.localPostIDFromObjectURL(quoteRef); ok {
			post.QuotedPostID = localID
		} else {
			post.QuotedPostID = interop.CanonicalRemoteID(model.ProtocolActivityPub, quoteRef)
		}
	}
	if len(note.OneOf) > 0 || len(note.AnyOf) > 0 {
		options := note.OneOf
		multiple := false
		if len(note.AnyOf) > 0 {
			options = note.AnyOf
			multiple = true
		}
		poll := &model.Poll{ID: model.NewID("poll"), Multiple: multiple, CreatedAt: createdAt}
		for _, opt := range options {
			text := stripHTML(opt.Name)
			if text == "" {
				continue
			}
			votes := 0
			if opt.Replies != nil {
				votes = opt.Replies.TotalItems
			}
			poll.Options = append(poll.Options, model.PollOption{
				ID:    model.NewID("opt"),
				Text:  text,
				Votes: votes,
			})
		}
		if len(poll.Options) >= 2 {
			if t, err := time.Parse(time.RFC3339, note.EndTime); err == nil {
				poll.ExpiresAt = &t
			}
			post.Poll = poll
		}
	}
	for _, att := range note.Attachment {
		if att.URL == "" {
			continue
		}
		post.Attachments = append(post.Attachments, model.Attachment{
			URL: s.proxyMediaURL(string(att.URL)), MediaType: att.MediaType,
			Description: att.Name, Width: att.Width, Height: att.Height,
		})
	}
	post.EmojiURLs = s.inboundEmojiURLs(note.Tag)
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
	existing.EmojiURLs = s.inboundEmojiURLs(note.Tag)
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
	kind, emoji, emojiURL := reactionFromActivity(act)
	if kind == "" {
		return nil
	}
	now := s.clock()
	actor := s.remoteAuthor(remote)
	originalKind := kind
	if emoji != "" {
		originalKind = kind + ":" + emoji
	}
	rec := model.Reaction{
		ID: model.NewID("reaction"), PostID: post.ID, Actor: actor, Kind: kind, Emoji: emoji,
		EmojiURL: emojiURL, OriginalKind: originalKind, Protocol: model.ProtocolActivityPub,
		SourceObjectID: act.ID, CreatedAt: now,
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

// reactionFromActivity maps ActivityPub Like / EmojiReact / Announce to a
// unified reaction. It understands Akkoma/Pleroma EmojiReact (content) and
// Misskey's Like extension (_misskey_reaction / content) including custom
// emoji tags.
func reactionFromActivity(act *Activity) (kind, emoji, emojiURL string) {
	switch act.Type {
	case "Like":
		raw := strings.TrimSpace(act.MisskeyReaction)
		if raw == "" {
			raw = strings.TrimSpace(act.Content)
		}
		if raw == "" || raw == "+" {
			return model.ReactionKindLike, "", ""
		}
		return model.ReactionKindEmoji, raw, emojiURLFromTags(act.Tag, raw)
	case "EmojiReact":
		raw := strings.TrimSpace(act.Content)
		if raw == "" {
			raw = strings.TrimSpace(act.MisskeyReaction)
		}
		if raw == "" {
			raw = strings.TrimSpace(ObjectString(act.Object, "content"))
		}
		if raw == "" {
			raw = strings.TrimSpace(ObjectString(act.Object, "emoji"))
		}
		if raw == "" {
			return "", "", ""
		}
		return model.ReactionKindEmoji, raw, emojiURLFromTags(act.Tag, raw)
	case "Announce":
		return model.ReactionKindRepost, "", ""
	}
	return "", "", ""
}

func emojiURLFromTags(tags []ActivityTag, emoji string) string {
	want := strings.Trim(emoji, ":")
	for _, tag := range tags {
		if tag.Icon == nil || strings.TrimSpace(tag.Icon.URL) == "" {
			continue
		}
		name := strings.TrimSpace(tag.Name)
		if name == emoji || strings.Trim(name, ":") == want {
			return strings.TrimSpace(tag.Icon.URL)
		}
	}
	return ""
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
