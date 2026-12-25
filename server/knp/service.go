package knp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

// Service errors.
var (
	ErrInvalidActivity = errors.New("knp: invalid activity")
	ErrNotFound        = errors.New("knp: not found")
	ErrForbidden       = errors.New("knp: forbidden")
)

const maxProcessedActivities = 4096

// Service implements KNP: local instance identity, inbound activity
// application and outbound delivery. It satisfies interop.NativeFederation.
type Service struct {
	store       *store.Memory
	key         *Key
	keyMu       sync.RWMutex
	keyPath     string
	protocols   []string
	domain      string
	instanceURL string
	clock       func() time.Time
	logger      *slog.Logger
	client      *Client

	mu             sync.Mutex
	processed      map[string]time.Time
	processedOrder []string

	retryMu      sync.Mutex
	retryQueue   []*retryJob
	retryBackoff []time.Duration
	retryTick    time.Duration
}

// NewService creates a KNP service for this instance.
func NewService(st *store.Memory, key *Key, domain, instanceURL string, clock func() time.Time, logger *slog.Logger) *Service {
	if clock == nil {
		clock = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:        st,
		key:          key,
		domain:       strings.ToLower(strings.TrimSpace(domain)),
		instanceURL:  strings.TrimRight(strings.TrimSpace(instanceURL), "/"),
		clock:        clock,
		logger:       logger,
		client:       NewClient(key, clock),
		processed:    make(map[string]time.Time),
		retryQueue:   loadPendingRetries(st),
		retryBackoff: append([]time.Duration(nil), defaultRetryBackoff...),
		retryTick:    15 * time.Second,
	}
}

// loadPendingRetries reads persisted retry jobs from the store so they are
// available immediately after a restart.
func loadPendingRetries(st *store.Memory) []*retryJob {
	jobs := st.ListDeliveryRetries()
	if len(jobs) == 0 {
		return nil
	}
	out := make([]*retryJob, 0, len(jobs))
	for _, job := range jobs {
		if job.Protocol != "" && job.Protocol != model.ProtocolKnotia {
			continue
		}
		if job.DeadLetter {
			continue
		}
		var act Activity
		if err := json.Unmarshal(job.Activity, &act); err != nil {
			continue
		}
		actCopy := act
		out = append(out, &retryJob{
			DeliveryID: job.DeliveryID,
			Domain:     job.Domain,
			Activity:   &actCopy,
			Attempts:   job.Attempts,
			NextAt:     job.NextAttemptAt,
		})
	}
	return out
}

// SetResolver overrides domain → base URL resolution on the outbound client.
func (s *Service) SetResolver(fn func(domain string) (string, error)) {
	s.client.SetResolver(fn)
}

// Client returns the outbound KNP client.
func (s *Service) Client() *Client { return s.client }

// SetKeyFile sets the file used to persist the instance key so rotations
// survive restarts. Without a key file keys rotate in memory only.
func (s *Service) SetKeyFile(path string) {
	s.keyMu.Lock()
	s.keyPath = path
	s.keyMu.Unlock()
}

// ActiveKey returns the current instance signing key.
func (s *Service) ActiveKey() *Key {
	s.keyMu.RLock()
	defer s.keyMu.RUnlock()
	return s.key
}

// RotationResult describes the outcome of a KNP key rotation.
type RotationResult struct {
	KeyID        string    `json:"keyId"`
	PublicKey    string    `json:"publicKey"`
	PreviousKeys int       `json:"previous_keys"`
	GraceUntil   time.Time `json:"grace_until"`
}

// RotateKey generates a new active instance key. The previous active public
// key stays valid for verification until now+grace and is published in the key
// document alongside the new key. Unexpired older previous keys are retained.
func (s *Service) RotateKey(grace time.Duration) (*RotationResult, error) {
	if grace <= 0 {
		grace = 7 * 24 * time.Hour
	}
	now := s.clock().UTC()
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if s.key == nil || !s.key.Ready() {
		return nil, fmt.Errorf("knp: active key is not ready")
	}
	newKey, err := NewKey(s.key.KeyID)
	if err != nil {
		return nil, err
	}
	previous := []PreviousKey{{PublicKey: s.key.PublicKey, ValidUntil: now.Add(grace)}}
	for _, prev := range s.key.ValidPreviousKeys(now) {
		if prev.PublicKey != s.key.PublicKey && prev.PublicKey != newKey.PublicKey {
			previous = append(previous, prev)
		}
	}
	newKey.PreviousKeys = previous
	if s.keyPath != "" {
		if err := writeKeyFile(s.keyPath, newKey); err != nil {
			return nil, err
		}
	}
	s.key = newKey
	s.client.SetKey(newKey)
	return &RotationResult{
		KeyID:        newKey.KeyID,
		PublicKey:    newKey.PublicKey,
		PreviousKeys: len(previous),
		GraceUntil:   now.Add(grace),
	}, nil
}

// KeyDocument returns the public key document (active key plus unexpired
// previous keys).
func (s *Service) KeyDocument() KeyDocument {
	key := s.ActiveKey()
	now := s.clock().UTC()
	doc := KeyDocument{
		KeyID:     key.KeyID,
		Algorithm: SignatureAlgorithm,
		PublicKey: key.PublicKey,
	}
	if prev := key.ValidPreviousKeys(now); len(prev) > 0 {
		doc.PreviousKeys = prev
	}
	return doc
}

// SetProtocols publishes the server-level protocol registry (the protocols
// this instance can interoperate with) in the discovery document.
func (s *Service) SetProtocols(protocols []string) {
	seen := make(map[string]bool, len(protocols))
	out := make([]string, 0, len(protocols))
	for _, p := range protocols {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	s.mu.Lock()
	s.protocols = out
	s.mu.Unlock()
}

// Discovery returns this instance's discovery document.
func (s *Service) Discovery() Discovery {
	key := s.ActiveKey()
	s.mu.Lock()
	protocols := append([]string(nil), s.protocols...)
	s.mu.Unlock()
	return Discovery{
		Knotia:       ProtocolVersion,
		Instance:     s.instanceURL,
		Domain:       s.domain,
		KeyID:        key.KeyID,
		PublicKey:    key.PublicKey,
		Inbox:        s.inboxURL(),
		Capabilities: Capabilities,
		Protocols:    protocols,
	}
}

func (s *Service) inboxURL() string {
	return s.instanceURL + "/knp/v1/inbox"
}

// wirePost returns a copy of post whose local media attachment URLs have been
// rewritten to absolute URLs on this instance so remote instances can load
// them.
var customEmojiTokenPattern = regexp.MustCompile(`:([A-Za-z0-9_+-]{1,32}):`)

func (s *Service) absoluteEmojiURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "/") {
		return s.instanceURL + raw
	}
	return raw
}

// catalogEmojiURL resolves an enabled custom emoji token/shortcode to an
// absolute image URL, or "" when it is not in the local catalog.
func (s *Service) catalogEmojiURL(emoji string) string {
	code := strings.ToLower(strings.Trim(strings.TrimSpace(emoji), ":"))
	if code == "" {
		return ""
	}
	entry, err := s.store.GetCustomEmoji(code)
	if err != nil || !entry.Enabled {
		return ""
	}
	return s.absoluteEmojiURL(entry.URL)
}

func (s *Service) emojiURLsForContent(content string) map[string]string {
	var out map[string]string
	for _, m := range customEmojiTokenPattern.FindAllStringSubmatch(content, -1) {
		code := strings.ToLower(m[1])
		if _, ok := out[code]; ok {
			continue
		}
		url := s.catalogEmojiURL(code)
		if url == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[code] = url
	}
	return out
}

func (s *Service) withEmojiURLs(existing map[string]string, content string) map[string]string {
	resolved := s.emojiURLsForContent(content)
	if len(existing) == 0 && len(resolved) == 0 {
		return nil
	}
	out := make(map[string]string, len(existing)+len(resolved))
	for code, url := range resolved {
		out[code] = url
	}
	for code, url := range existing {
		if url != "" {
			out[code] = url
		}
	}
	return out
}

func (s *Service) withFallbackEmojiURLs(existing map[string]string, content string) map[string]string {
	resolved := s.emojiURLsForContent(content)
	if len(existing) == 0 && len(resolved) == 0 {
		return nil
	}
	out := make(map[string]string, len(existing)+len(resolved))
	for code, url := range resolved {
		out[code] = url
	}
	for code, url := range existing {
		if url != "" {
			out[code] = url
		}
	}
	return out
}

func (s *Service) wirePost(post model.Post) model.Post {
	cp := post
	if len(cp.Attachments) > 0 {
		cp.Attachments = make([]model.Attachment, len(post.Attachments))
		for i, att := range post.Attachments {
			cp.Attachments[i] = att
			if strings.HasPrefix(att.URL, "/") {
				cp.Attachments[i].URL = s.instanceURL + att.URL
			}
		}
	}
	cp.EmojiURLs = s.withEmojiURLs(post.EmojiURLs, post.Content)
	if cp.QuotedPostID != "" && cp.QuotedSnapshot == nil && cp.QuotedPostID != cp.ID {
		if target, err := s.store.GetPost(cp.QuotedPostID); err == nil && !target.Deleted {
			snap := *target
			snap.Original = nil
			snap.QuotedSnapshot = nil
			snap.EmojiURLs = s.withEmojiURLs(target.EmojiURLs, target.Content)
			cp.QuotedSnapshot = &snap
		}
	} else if cp.QuotedSnapshot != nil {
		snap := *cp.QuotedSnapshot
		snap.EmojiURLs = s.withEmojiURLs(snap.EmojiURLs, snap.Content)
		cp.QuotedSnapshot = &snap
	}
	return cp
}

// ---- Outbound (interop.NativeFederation) ----

// DeliverPost sends a Create activity to the remote followers of account and,
// when post is a reply to a remote KNOTIA post, to that post's instance.
func (s *Service) DeliverPost(ctx context.Context, account *model.Account, post model.Post, replyTo *model.Post) []model.Delivery {
	now := s.clock()
	targets := make(map[string]map[string]struct{})
	add := func(domain, actorID string) {
		if domain == "" || domain == s.domain || actorID == "" {
			return
		}
		if targets[domain] == nil {
			targets[domain] = make(map[string]struct{})
		}
		targets[domain][actorID] = struct{}{}
	}
	for _, f := range s.store.ListFollowers(account.ID) {
		if f.Follower.Protocol == model.ProtocolKnotia && f.Follower.LocalAccountID == "" && f.Follower.Instance != "" {
			add(f.Follower.Instance, f.Follower.ID)
		}
	}
	if replyTo != nil && replyTo.Source.Protocol == model.ProtocolKnotia &&
		replyTo.Source.SourceInstance != "" && replyTo.Source.SourceInstance != s.domain {
		add(replyTo.Source.SourceInstance, replyTo.Author.ID)
	}

	deliveries := make([]model.Delivery, 0, len(targets))
	for domain, set := range targets {
		to := make([]string, 0, len(set))
		for id := range set {
			to = append(to, id)
		}
		sort.Strings(to)
		d := model.Delivery{
			ID:         model.NewID("delivery"),
			AccountID:  account.ID,
			Protocol:   model.ProtocolKnotia,
			Capability: "create",
			Target:     domain,
			CreatedAt:  now,
		}
		if !s.store.IsInstanceAllowed(domain) {
			d.Status = model.DeliveryRefused
			d.Reason = "instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		act, err := NewActivity(ActivityCreate, account.ID, s.wirePost(post), to, now)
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

// DeliverDelete sends a Delete activity for a native post to remote followers
// of its author.
func (s *Service) DeliverDelete(ctx context.Context, account *model.Account, post model.Post) []model.Delivery {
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
			ID:         model.NewID("delivery"),
			AccountID:  account.ID,
			Protocol:   model.ProtocolKnotia,
			Capability: "delete",
			Target:     domain,
			CreatedAt:  now,
		}
		if !s.store.IsInstanceAllowed(domain) {
			d.Status = model.DeliveryRefused
			d.Reason = "instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		act, err := NewActivity(ActivityDelete, account.ID, ObjectRef{ID: post.ID}, to, now)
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

// DeliverUpdate sends an Update activity with the edited post to remote
// followers of its author.
func (s *Service) DeliverUpdate(ctx context.Context, account *model.Account, post model.Post) []model.Delivery {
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
			ID:         model.NewID("delivery"),
			AccountID:  account.ID,
			Protocol:   model.ProtocolKnotia,
			Capability: "update",
			Target:     domain,
			CreatedAt:  now,
		}
		if !s.store.IsInstanceAllowed(domain) {
			d.Status = model.DeliveryRefused
			d.Reason = "instance is blocked by federation policy"
			s.store.AddDelivery(d)
			deliveries = append(deliveries, d)
			continue
		}
		act, err := NewActivity(ActivityUpdate, account.ID, s.wirePost(post), to, now)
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

// DeliverVote sends a Vote activity for a poll on a remote KNOTIA post to the
// post's origin instance.
func (s *Service) DeliverVote(ctx context.Context, account *model.Account, target model.Post, optionIDs []string) *model.Delivery {
	now := s.clock()
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  account.ID,
		Protocol:   model.ProtocolKnotia,
		Capability: "vote",
		Target:     target.ID,
		CreatedAt:  now,
	}
	domain := target.Source.SourceInstance
	if target.Source.Protocol != model.ProtocolKnotia || domain == "" || domain == s.domain {
		d.Status = model.DeliveryFailed
		d.Reason = "target is not a remote KNOTIA post"
		s.store.AddDelivery(*d)
		return d
	}
	if !s.store.IsInstanceAllowed(domain) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}
	payload := VoteObject{PostID: target.ID, OptionIDs: append([]string(nil), optionIDs...)}
	act, err := NewActivity(ActivityVote, account.ID, payload, []string{target.Author.ID}, now)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	if err := s.client.SendActivity(ctx, domain, act); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = act.ID
	}
	s.store.AddDelivery(*d)
	if d.Status == model.DeliveryFailed {
		s.scheduleRetry(d, domain, act)
	}
	return d
}

// DeliverReaction sends Like / EmojiReact / Announce for a remote KNOTIA post.
func (s *Service) DeliverReaction(ctx context.Context, account *model.Account, target model.Post, kind, emoji string) *model.Delivery {
	now := s.clock()
	objectID := target.Source.SourceObjectID
	if objectID == "" {
		objectID = target.ID
	}
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  account.ID,
		Protocol:   model.ProtocolKnotia,
		Capability: reactionCapability(kind),
		Target:     objectID,
		CreatedAt:  now,
	}
	domain := target.Source.SourceInstance
	if domain == "" || domain == s.domain {
		d.Status = model.DeliveryFailed
		d.Reason = "target is not a remote KNOTIA post"
		s.store.AddDelivery(*d)
		return d
	}
	if !s.store.IsInstanceAllowed(domain) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}

	var activityType string
	switch kind {
	case model.ReactionKindLike:
		activityType = ActivityLike
	case model.ReactionKindEmoji:
		activityType = ActivityEmojiReact
	case model.ReactionKindRepost:
		activityType = ActivityAnnounce
	default:
		d.Status = model.DeliveryFailed
		d.Reason = fmt.Sprintf("unknown reaction kind %q", kind)
		s.store.AddDelivery(*d)
		return d
	}
	act, err := NewActivity(activityType, account.ID, ObjectRef{ID: objectID}, []string{target.Author.ID}, now)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	act.Emoji = emoji
	act.EmojiURL = s.catalogEmojiURL(emoji)
	if err := s.client.SendActivity(ctx, domain, act); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = act.ID
	}
	s.store.AddDelivery(*d)
	if d.Status == model.DeliveryFailed {
		s.scheduleRetry(d, domain, act)
	}
	return d
}

// DeliverReactionUndo sends an Undo activity retracting a previously
// delivered Like / EmojiReact / Announce on a remote KNOTIA post.
func (s *Service) DeliverReactionUndo(ctx context.Context, account *model.Account, target model.Post, kind, emoji, activityID string) *model.Delivery {
	now := s.clock()
	capability := "unlike"
	activityType := ActivityLike
	switch kind {
	case model.ReactionKindEmoji:
		capability = "undo_emoji_react"
		activityType = ActivityEmojiReact
	case model.ReactionKindRepost:
		capability = "undo_announce"
		activityType = ActivityAnnounce
	}
	domain := target.Source.SourceInstance
	d := &model.Delivery{
		ID: model.NewID("delivery"), AccountID: account.ID, Protocol: model.ProtocolKnotia,
		Capability: capability, Target: strings.TrimSpace(activityID), CreatedAt: now,
	}
	if domain == "" || domain == s.domain {
		d.Status = model.DeliveryFailed
		d.Reason = "target is not a remote KNOTIA post"
		s.store.AddDelivery(*d)
		return d
	}
	if strings.TrimSpace(activityID) == "" {
		d.Status = model.DeliveryFailed
		d.Reason = "original reaction activity ID is unknown"
		s.store.AddDelivery(*d)
		return d
	}
	if !s.store.IsInstanceAllowed(domain) {
		d.Status = model.DeliveryRefused
		d.Reason = "instance is blocked by federation policy"
		s.store.AddDelivery(*d)
		return d
	}
	act, err := NewActivity(ActivityUndo, account.ID, ObjectRef{ID: activityID, Type: activityType}, []string{target.Author.ID}, now)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return d
	}
	act.Emoji = emoji
	act.EmojiURL = s.catalogEmojiURL(emoji)
	if err := s.client.SendActivity(ctx, domain, act); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = act.ID
	}
	s.store.AddDelivery(*d)
	if d.Status == model.DeliveryFailed {
		s.scheduleRetry(d, domain, act)
	}
	return d
}

// FollowRemote resolves a remote KNOTIA handle and sends a Follow activity to
// its instance.
func (s *Service) FollowRemote(ctx context.Context, account *model.Account, handle, domain string) (*model.Follow, *model.Delivery, error) {
	if !s.store.IsInstanceAllowed(domain) {
		return nil, nil, fmt.Errorf("knp: federation with %s is disabled by policy", domain)
	}
	now := s.clock()
	doc, err := s.client.FetchUser(ctx, domain, handle)
	if err != nil {
		return nil, nil, err
	}
	followee := model.Author{
		Protocol:    model.ProtocolKnotia,
		ID:          doc.ID,
		Handle:      doc.Handle,
		DisplayName: doc.DisplayName,
		AvatarURL:   doc.AvatarURL,
		Instance:    domain,
	}
	if followee.Handle == "" {
		followee.Handle = handle
	}
	d := &model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  account.ID,
		Protocol:   model.ProtocolKnotia,
		Capability: "follow",
		Target:     doc.ID,
		CreatedAt:  now,
	}
	act, err := NewActivity(ActivityFollow, account.ID, ObjectRef{ID: doc.ID}, []string{doc.ID}, now)
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		return nil, d, err
	}
	if err := s.client.SendActivity(ctx, domain, act); err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.store.AddDelivery(*d)
		s.scheduleRetry(d, domain, act)
		return nil, d, err
	}
	d.Status = model.DeliveryDelivered
	d.RemoteObjectID = act.ID
	s.store.AddDelivery(*d)

	rec := model.Follow{
		ID:        model.NewID("follow"),
		Follower:  model.AuthorFromAccount(account),
		Followee:  followee,
		Protocol:  model.ProtocolKnotia,
		CreatedAt: now,
	}
	stored, _ := s.store.AddFollow(&rec)
	return stored, d, nil
}

// FetchRemoteObject fetches a public object from a remote KNOTIA instance on
// demand (provenance is preserved in the returned post).
func (s *Service) FetchRemoteObject(ctx context.Context, domain, id string) (*model.Post, error) {
	d, err := s.client.Discover(ctx, domain)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(d.Instance, "/") + "/knp/v1/objects/" + url.PathEscape(id)
	data, err := s.client.getJSON(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var post model.Post
	if err := json.Unmarshal(data, &post); err != nil {
		return nil, fmt.Errorf("knp: decode remote object: %w", err)
	}
	if post.ID == "" {
		return nil, fmt.Errorf("knp: remote object has no id")
	}
	return &post, nil
}

// ---- Inbound activity application ----

func (s *Service) apply(ctx context.Context, a *Activity, fromDomain string) error {
	switch a.Type {
	case ActivityCreate:
		return s.applyCreate(ctx, a, fromDomain)
	case ActivityUpdate:
		return s.applyUpdate(ctx, a, fromDomain)
	case ActivityDelete:
		return s.applyDelete(ctx, a, fromDomain)
	case ActivityFollow:
		return s.applyFollow(ctx, a, fromDomain)
	case ActivityAccept, ActivityReject:
		// Acknowledgement of an outbound Follow; the follow is already stored
		// optimistically when sent.
		return nil
	case ActivityLike, ActivityEmojiReact, ActivityAnnounce:
		return s.applyReaction(ctx, a, fromDomain)
	case ActivityUndo:
		return s.applyUndoReaction(a)
	case ActivityVote:
		return s.applyVote(ctx, a, fromDomain)
	case ActivityMove:
		return s.applyMove(a)
	default:
		// Unknown activity types are ignored (KNP-0001 §7).
		return nil
	}
}

func (s *Service) applyCreate(ctx context.Context, a *Activity, fromDomain string) error {
	var post model.Post
	if err := json.Unmarshal(a.Object, &post); err != nil {
		return fmt.Errorf("%w: create object: %v", ErrInvalidActivity, err)
	}
	if post.ID == "" || !strings.HasPrefix(post.ID, "urn:knotia:") {
		return fmt.Errorf("%w: create object needs a urn:knotia identifier", ErrInvalidActivity)
	}
	if post.Author.ID == "" {
		post.Author.ID = a.Actor
	}
	if post.Author.ID != a.Actor {
		return fmt.Errorf("%w: object author does not match activity actor", ErrInvalidActivity)
	}

	now := s.clock()
	createdAt := post.CreatedAt
	if createdAt.IsZero() {
		createdAt = a.Published
	}
	if createdAt.IsZero() {
		createdAt = now
	}
	visibility := post.Visibility
	if !visibility.Valid() {
		visibility = model.VisibilityPublic
	}
	post.Author.Protocol = model.ProtocolKnotia
	post.Author.Instance = fromDomain
	post.Author.LocalAccountID = ""
	if post.Author.Handle == "" {
		post.Author.Handle = post.Author.ID
	}
	post.Visibility = visibility
	post.CreatedAt = createdAt
	post.EmojiURLs = s.withFallbackEmojiURLs(post.EmojiURLs, post.Content)
	post.Deleted = false
	post.DeletedAt = nil
	post.UpdatedAt = nil
	post.Edited = false
	post.Source = model.Source{
		Protocol:           model.ProtocolKnotia,
		CanonicalObjectID:  post.ID,
		SourceObjectID:     post.ID,
		SourceAuthorID:     post.Author.ID,
		SourceInstance:     fromDomain,
		OriginalTimestamp:  createdAt,
		ReceivedTimestamp:  now,
		SignatureReference: a.ID,
	}

	if existing, err := s.store.GetPost(post.ID); err == nil {
		// Idempotent redelivery: keep the first copy unless it was deleted.
		if existing.Deleted {
			return nil
		}
		return nil
	}
	if err := s.store.CreatePost(&post); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil
		}
		return err
	}

	if post.InReplyTo != "" {
		if parent, err := s.store.GetPost(post.InReplyTo); err == nil {
			if recipient := parent.Author.LocalAccountID; recipient != "" {
				s.store.AddNotification(&model.Notification{
					ID:        model.NewID("notif"),
					AccountID: recipient,
					Type:      model.NotificationReply,
					PostID:    post.ID,
					Actor:     post.Author,
					Summary:   "replied to your post",
					CreatedAt: now,
				})
			}
		}
	}
	return nil
}

func (s *Service) applyUpdate(ctx context.Context, a *Activity, fromDomain string) error {
	existing, err := s.store.GetPost(a.ObjectID())
	if err != nil {
		return nil
	}
	if err := s.authorizeObjectMutation(existing, a, fromDomain); err != nil {
		return err
	}
	var update model.Post
	if err := json.Unmarshal(a.Object, &update); err != nil {
		return fmt.Errorf("%w: update object: %v", ErrInvalidActivity, err)
	}
	if strings.TrimSpace(update.Content) == "" && len(update.Attachments) == 0 && update.Poll == nil {
		return fmt.Errorf("%w: update has empty content", ErrInvalidActivity)
	}
	now := s.clock()
	contentChanged := existing.Content != update.Content ||
		existing.ContentWarning != update.ContentWarning ||
		!attachmentsEqual(existing.Attachments, update.Attachments)
	existing.Content = update.Content
	existing.ContentWarning = update.ContentWarning
	existing.EmojiURLs = s.withFallbackEmojiURLs(update.EmojiURLs, update.Content)
	existing.Attachments = update.Attachments
	existing.Tags = update.Tags
	existing.Mentions = update.Mentions
	if update.Visibility.Valid() {
		existing.Visibility = update.Visibility
	}
	if update.Poll != nil {
		existing.Poll = update.Poll
	}
	if update.QuotedPostID != "" {
		existing.QuotedPostID = update.QuotedPostID
		existing.QuotedSnapshot = update.QuotedSnapshot
	}
	if update.Edited || contentChanged {
		existing.Edited = true
		if update.UpdatedAt != nil {
			existing.UpdatedAt = update.UpdatedAt
		} else {
			existing.UpdatedAt = &now
		}
	}
	return s.store.SavePost(existing)
}

func attachmentsEqual(a, b []model.Attachment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// applyVote applies a remote Vote activity on a poll of a local post, updates
// the aggregated counts, notifies the author and syncs the updated post back
// to the voting instance.
func (s *Service) applyVote(ctx context.Context, a *Activity, fromDomain string) error {
	var vote VoteObject
	if err := json.Unmarshal(a.Object, &vote); err != nil || vote.PostID == "" || len(vote.OptionIDs) == 0 {
		return fmt.Errorf("%w: vote object is invalid", ErrInvalidActivity)
	}
	post, err := s.store.GetPost(vote.PostID)
	if err != nil || post.Deleted {
		return ErrNotFound
	}
	if post.Author.LocalAccountID == "" || post.Source.SourceInstance != s.domain {
		return fmt.Errorf("%w: votes are only accepted by the origin instance", ErrForbidden)
	}
	if post.Poll == nil {
		return fmt.Errorf("%w: post has no poll", ErrInvalidActivity)
	}
	now := s.clock()
	if post.Poll.Expired(now) {
		return fmt.Errorf("%w: poll has ended", ErrInvalidActivity)
	}
	optionIDs := make([]string, 0, len(vote.OptionIDs))
	seen := make(map[string]bool, len(vote.OptionIDs))
	for _, id := range vote.OptionIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		optionIDs = append(optionIDs, id)
	}
	if len(optionIDs) == 0 {
		return fmt.Errorf("%w: vote has no options", ErrInvalidActivity)
	}
	if !post.Poll.Multiple && len(optionIDs) != 1 {
		return fmt.Errorf("%w: poll accepts a single choice", ErrInvalidActivity)
	}
	valid := make(map[string]bool, len(post.Poll.Options))
	for _, opt := range post.Poll.Options {
		valid[opt.ID] = true
	}
	for _, id := range optionIDs {
		if !valid[id] {
			return fmt.Errorf("%w: unknown poll option", ErrInvalidActivity)
		}
	}
	updated, err := s.store.VotePoll(post.ID, "remote:"+a.Actor, optionIDs, now)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil
		}
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%w: unknown poll option", ErrInvalidActivity)
		}
		return err
	}
	voter := s.remoteAuthor(ctx, a.Actor, fromDomain)
	if recipient := post.Author.LocalAccountID; recipient != "" {
		s.store.AddNotification(&model.Notification{
			ID:        model.NewID("notif"),
			AccountID: recipient,
			Type:      "poll_vote",
			PostID:    post.ID,
			Actor:     voter,
			Summary:   "voted in your poll",
			CreatedAt: now,
		})
	}
	if fromDomain != "" {
		if act, err := NewActivity(ActivityUpdate, post.Author.ID, s.wirePost(*updated), []string{a.Actor}, now); err == nil {
			if err := s.client.SendActivity(ctx, fromDomain, act); err != nil {
				s.logger.Warn("knp: poll update sync failed", "domain", fromDomain, "err", err)
			}
		}
	}
	return nil
}

func (s *Service) applyDelete(ctx context.Context, a *Activity, fromDomain string) error {
	existing, err := s.store.GetPost(a.ObjectID())
	if err != nil {
		return nil
	}
	if err := s.authorizeObjectMutation(existing, a, fromDomain); err != nil {
		return err
	}
	if existing.Deleted {
		return nil
	}
	now := s.clock()
	existing.Deleted = true
	existing.DeletedAt = &now
	return s.store.SavePost(existing)
}

func (s *Service) authorizeObjectMutation(post *model.Post, a *Activity, fromDomain string) error {
	if post.Author.ID != a.Actor {
		return fmt.Errorf("%w: actor does not own the object", ErrForbidden)
	}
	if fromDomain != "" && post.Source.SourceInstance != "" && post.Source.SourceInstance != fromDomain {
		return fmt.Errorf("%w: object belongs to another instance", ErrForbidden)
	}
	return nil
}

func (s *Service) applyFollow(ctx context.Context, a *Activity, fromDomain string) error {
	targetID := a.ObjectID()
	if targetID == "" {
		return fmt.Errorf("%w: follow object has no id", ErrInvalidActivity)
	}
	target, err := s.store.GetAccount(targetID)
	if err != nil {
		return ErrNotFound
	}
	now := s.clock()
	follower := s.remoteAuthor(ctx, a.Actor, fromDomain)
	rec := model.Follow{
		ID:        model.NewID("follow"),
		Follower:  follower,
		Followee:  model.AuthorFromAccount(target),
		Protocol:  model.ProtocolKnotia,
		CreatedAt: now,
	}
	_, created := s.store.AddFollow(&rec)
	if created {
		s.store.AddNotification(&model.Notification{
			ID:        model.NewID("notif"),
			AccountID: target.ID,
			Type:      model.NotificationFollow,
			Actor:     follower,
			Summary:   "followed you",
			CreatedAt: now,
		})
	}

	// Acknowledge the follow with an Accept activity (best effort).
	act, err := NewActivity(ActivityAccept, target.ID, ObjectRef{ID: a.ID, Type: ActivityFollow, Actor: a.Actor}, []string{a.Actor}, now)
	d := model.Delivery{
		ID:         model.NewID("delivery"),
		AccountID:  target.ID,
		Protocol:   model.ProtocolKnotia,
		Capability: "follow_accept",
		Target:     fromDomain,
		CreatedAt:  now,
	}
	if err == nil {
		err = s.client.SendActivity(ctx, fromDomain, act)
	}
	if err != nil {
		d.Status = model.DeliveryFailed
		d.Reason = err.Error()
		s.logger.Warn("knp: follow accept delivery failed", "target", fromDomain, "err", err)
	} else {
		d.Status = model.DeliveryDelivered
		d.RemoteObjectID = act.ID
	}
	s.store.AddDelivery(d)
	if d.Status == model.DeliveryFailed && act != nil {
		s.scheduleRetry(&d, fromDomain, act)
	}
	return nil
}

func (s *Service) applyUndoReaction(a *Activity) error {
	sourceID := a.ObjectID()
	if sourceID == "" || strings.TrimSpace(a.Actor) == "" {
		return nil
	}
	s.store.RemoveReactionBySourceIDAndActor(sourceID, a.Actor)
	return nil
}

func (s *Service) applyReaction(ctx context.Context, a *Activity, fromDomain string) error {
	objectID := a.ObjectID()
	if objectID == "" {
		return fmt.Errorf("%w: reaction object has no id", ErrInvalidActivity)
	}
	post, err := s.store.GetPost(objectID)
	if err != nil || post.Deleted {
		// Out-of-order delivery or deleted target: ignore.
		return nil
	}
	var kind, emoji string
	switch a.Type {
	case ActivityLike:
		kind = model.ReactionKindLike
	case ActivityEmojiReact:
		kind = model.ReactionKindEmoji
		emoji = strings.TrimSpace(a.Emoji)
		if emoji == "" {
			return fmt.Errorf("%w: EmojiReact requires an emoji", ErrInvalidActivity)
		}
	case ActivityAnnounce:
		kind = model.ReactionKindRepost
	}
	now := s.clock()
	actor := s.remoteAuthor(ctx, a.Actor, fromDomain)
	originalKind := kind
	if emoji != "" {
		originalKind = kind + ":" + emoji
	}
	emojiURL := strings.TrimSpace(a.EmojiURL)
	if emojiURL == "" && emoji != "" {
		emojiURL = s.catalogEmojiURL(emoji)
	}
	rec := model.Reaction{
		ID:             model.NewID("reaction"),
		PostID:         post.ID,
		Actor:          actor,
		Kind:           kind,
		Emoji:          emoji,
		EmojiURL:       emojiURL,
		OriginalKind:   originalKind,
		Protocol:       model.ProtocolKnotia,
		SourceObjectID: a.ID,
		CreatedAt:      now,
	}
	_, created := s.store.AddReaction(&rec)
	if created {
		if recipient := post.Author.LocalAccountID; recipient != "" {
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
				ID:        model.NewID("notif"),
				AccountID: recipient,
				Type:      notifType,
				PostID:    post.ID,
				Actor:     actor,
				Summary:   summary,
				CreatedAt: now,
			})
		}
	}
	return nil
}

// remoteAuthor builds the Author representation of a remote KNOTIA actor,
// fetching its profile document when available.
func (s *Service) remoteAuthor(ctx context.Context, actorID, fromDomain string) model.Author {
	author := model.Author{
		Protocol: model.ProtocolKnotia,
		ID:       actorID,
		Handle:   actorID,
		Instance: fromDomain,
	}
	if fromDomain == "" {
		return author
	}
	doc, err := s.client.FetchUser(ctx, fromDomain, actorID)
	if err != nil || doc == nil {
		return author
	}
	if doc.Handle != "" {
		author.Handle = doc.Handle
	}
	author.DisplayName = doc.DisplayName
	author.AvatarURL = doc.AvatarURL
	if author.Instance == "" {
		author.Instance = doc.Instance
	}
	return author
}

func reactionCapability(kind string) string {
	switch kind {
	case model.ReactionKindLike:
		return "like"
	case model.ReactionKindEmoji:
		return "emoji_react"
	case model.ReactionKindRepost:
		return "announce"
	default:
		return kind
	}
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
