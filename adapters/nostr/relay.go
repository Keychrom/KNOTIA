package nostr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	gonostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

var _ adapter.ProofVerifier = (*Adapter)(nil)

const (
	proofMaxSkew      = 10 * time.Minute
	proofMinLength    = 16
	relayQueryTimeout = 7 * time.Second
)

// PublishReport summarizes broadcasting a signed event to the relay pool.
type PublishReport struct {
	EventID        string   `json:"event_id"`
	AcceptedRelays []string `json:"accepted_relays,omitempty"`
	RejectedRelays []string `json:"rejected_relays,omitempty"`
}

func (a *Adapter) querySingle(ctx context.Context, filter gonostr.Filter) (*gonostr.RelayEvent, error) {
	relays := a.Relays()
	if a.pool == nil || len(relays) == 0 {
		return nil, fmt.Errorf("%w: no Nostr relays configured", adapter.ErrNotImplemented)
	}
	queryCtx, cancel := context.WithTimeout(ctx, relayQueryTimeout)
	defer cancel()
	ev := a.pool.QuerySingle(queryCtx, relays, filter)
	if ev == nil || ev.Event == nil {
		return nil, fmt.Errorf("%w: no matching event found on configured relays", adapter.ErrNotFound)
	}
	return ev, nil
}

func relayHost(ie *gonostr.RelayEvent) string {
	if ie == nil || ie.Relay == nil {
		return ""
	}
	u, err := url.Parse(ie.Relay.URL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func encodeNpub(pubkeyHex string) string {
	if pubkeyHex == "" {
		return ""
	}
	npub, err := nip19.EncodePublicKey(pubkeyHex)
	if err != nil {
		return ""
	}
	return npub
}

// IdentityPubKeyHex resolves a Nostr identifier (npub, nprofile, 64-char hex,
// or NIP-05 handle user@domain) to a hex public key.
func (a *Adapter) IdentityPubKeyHex(ctx context.Context, identifier string) (string, error) {
	id := strings.TrimSpace(identifier)
	if id == "" {
		return "", fmt.Errorf("%w: empty Nostr identifier", adapter.ErrNotFound)
	}
	if strings.HasPrefix(strings.ToLower(id), "nostr:") {
		id = strings.TrimSpace(id[6:])
	}
	lower := strings.ToLower(id)
	if strings.HasPrefix(lower, "npub1") || strings.HasPrefix(lower, "nprofile1") {
		_, v, err := nip19.Decode(id)
		if err != nil {
			return "", fmt.Errorf("%w: invalid bech32 identifier: %v", adapter.ErrNotFound, err)
		}
		switch x := v.(type) {
		case string:
			if gonostr.IsValid32ByteHex(x) {
				return strings.ToLower(x), nil
			}
		case gonostr.ProfilePointer:
			if gonostr.IsValid32ByteHex(x.PublicKey) {
				return strings.ToLower(x.PublicKey), nil
			}
		case *gonostr.ProfilePointer:
			if x != nil && gonostr.IsValid32ByteHex(x.PublicKey) {
				return strings.ToLower(x.PublicKey), nil
			}
		}
		return "", fmt.Errorf("%w: unsupported Nostr identifier", adapter.ErrNotFound)
	}
	if gonostr.IsValid32ByteHex(id) {
		return strings.ToLower(id), nil
	}
	if strings.Contains(id, "@") {
		return a.resolveNIP05(ctx, id)
	}
	return "", fmt.Errorf("%w: unrecognized Nostr identifier %q", adapter.ErrNotFound, identifier)
}

func (a *Adapter) resolveNIP05(ctx context.Context, identifier string) (string, error) {
	handle := strings.TrimPrefix(identifier, "@")
	parts := strings.Split(handle, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("%w: malformed NIP-05 identifier %q", adapter.ErrNotFound, identifier)
	}
	name, domain := parts[0], strings.ToLower(parts[1])
	scheme := "https"
	if strings.HasPrefix(domain, "127.0.0.1") || strings.HasPrefix(domain, "localhost") {
		scheme = "http"
	}
	endpoint := scheme + "://" + domain + "/.well-known/nostr.json?name=" + url.QueryEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("nostr: NIP-05 lookup %s: %w", handle, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: NIP-05 lookup for %s returned status %d", adapter.ErrNotFound, handle, resp.StatusCode)
	}
	var doc struct {
		Names map[string]string `json:"names"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return "", fmt.Errorf("nostr: decode NIP-05 document: %w", err)
	}
	pk := doc.Names[name]
	if pk == "" {
		pk = doc.Names[strings.ToLower(name)]
	}
	if !gonostr.IsValid32ByteHex(pk) {
		return "", fmt.Errorf("%w: NIP-05 document has no valid pubkey for %s", adapter.ErrNotFound, handle)
	}
	return strings.ToLower(pk), nil
}

// FetchProfile reads the latest kind 0 metadata for identifier from the relay
// pool. When no metadata event exists, a minimal profile from the key is
// returned.
func (a *Adapter) FetchProfile(ctx context.Context, identifier string) (*adapter.RemoteProfile, error) {
	pubkey, err := a.IdentityPubKeyHex(ctx, identifier)
	if err != nil {
		return nil, err
	}
	ev, err := a.querySingle(ctx, gonostr.Filter{
		Kinds:   []int{gonostr.KindProfileMetadata},
		Authors: []string{pubkey},
		Limit:   1,
	})
	if err != nil {
		if errors.Is(err, adapter.ErrNotFound) {
			return &adapter.RemoteProfile{
				Protocol: model.ProtocolNostr,
				ID:       pubkey,
				Handle:   encodeNpub(pubkey),
			}, nil
		}
		return nil, err
	}
	return profileFromMetadataEvent(ev, pubkey), nil
}

func profileFromMetadataEvent(ev *gonostr.RelayEvent, pubkey string) *adapter.RemoteProfile {
	if ev == nil || ev.Event == nil {
		return &adapter.RemoteProfile{Protocol: model.ProtocolNostr, ID: pubkey, Handle: encodeNpub(pubkey)}
	}
	var meta struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		About       string `json:"about"`
		Picture     string `json:"picture"`
		NIP05       string `json:"nip05"`
	}
	_ = json.Unmarshal([]byte(ev.Content), &meta)
	display := meta.DisplayName
	if display == "" {
		display = meta.Name
	}
	handle := encodeNpub(pubkey)
	if meta.NIP05 != "" {
		handle = "@" + strings.TrimPrefix(strings.TrimSpace(meta.NIP05), "@")
	}
	raw, _ := json.Marshal(ev.Event)
	return &adapter.RemoteProfile{
		Protocol:    model.ProtocolNostr,
		ID:          pubkey,
		Handle:      handle,
		DisplayName: display,
		Bio:         meta.About,
		AvatarURL:   meta.Picture,
		Instance:    relayHost(ev),
		Raw:         raw,
	}
}

// fetchProfiles loads kind 0 metadata for many pubkeys with a single query per
// relay, keeping the newest metadata event for each author.
func (a *Adapter) fetchProfiles(ctx context.Context, pubkeys []string) map[string]*adapter.RemoteProfile {
	out := make(map[string]*adapter.RemoteProfile, len(pubkeys))
	if len(pubkeys) == 0 {
		return out
	}
	events := a.queryAll(ctx, gonostr.Filter{
		Kinds:   []int{gonostr.KindProfileMetadata},
		Authors: pubkeys,
		Limit:   len(pubkeys) * 2,
	})
	latest := make(map[string]*gonostr.RelayEvent, len(pubkeys))
	for _, ie := range events {
		if ie == nil || ie.Event == nil {
			continue
		}
		prev := latest[ie.Event.PubKey]
		if prev == nil || ie.Event.CreatedAt > prev.Event.CreatedAt {
			latest[ie.Event.PubKey] = ie
		}
	}
	for pubkey, ie := range latest {
		out[pubkey] = profileFromMetadataEvent(ie, pubkey)
	}
	return out
}

func normalizeEventID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(id), "nostr:") {
		id = strings.TrimSpace(id[6:])
	}
	if gonostr.IsValid32ByteHex(id) {
		return strings.ToLower(id), nil
	}
	lower := strings.ToLower(id)
	if strings.HasPrefix(lower, "note1") || strings.HasPrefix(lower, "nevent1") {
		_, v, err := nip19.Decode(id)
		if err != nil {
			return "", fmt.Errorf("%w: invalid note identifier: %v", adapter.ErrNotFound, err)
		}
		switch x := v.(type) {
		case string:
			if gonostr.IsValid32ByteHex(x) {
				return strings.ToLower(x), nil
			}
		case gonostr.EventPointer:
			if gonostr.IsValid32ByteHex(x.ID) {
				return strings.ToLower(x.ID), nil
			}
		case *gonostr.EventPointer:
			if x != nil && gonostr.IsValid32ByteHex(x.ID) {
				return strings.ToLower(x.ID), nil
			}
		}
	}
	return "", fmt.Errorf("%w: unrecognized Nostr event identifier %q", adapter.ErrNotFound, raw)
}

// replyTargetFromTags extracts the NIP-10 reply target from e tags, preferring
// the tag marked "reply", then the last e tag.
func replyTargetFromTags(tags gonostr.Tags) string {
	reply, last := "", ""
	for _, tag := range tags {
		if len(tag) < 2 || tag[0] != "e" {
			continue
		}
		id := tag[1]
		last = id
		if len(tag) >= 4 && tag[3] == "reply" && reply == "" {
			reply = id
		}
	}
	if reply != "" {
		return reply
	}
	return last
}

// FetchPost reads a kind 1 note by event ID from the relay pool.
func (a *Adapter) FetchPost(ctx context.Context, objectID string) (*adapter.RemotePost, error) {
	id, err := normalizeEventID(objectID)
	if err != nil {
		return nil, err
	}
	ev, err := a.querySingle(ctx, gonostr.Filter{
		Kinds: []int{gonostr.KindTextNote},
		IDs:   []string{id},
		Limit: 1,
	})
	if err != nil {
		return nil, err
	}
	profile, err := a.FetchProfile(ctx, ev.PubKey)
	if err != nil || profile == nil {
		profile = &adapter.RemoteProfile{
			Protocol: model.ProtocolNostr,
			ID:       ev.PubKey,
			Handle:   encodeNpub(ev.PubKey),
		}
	}
	tags := make([]model.Tag, 0)
	var mentions []string
	for _, tag := range ev.Tags {
		if len(tag) < 2 || tag[1] == "" {
			continue
		}
		switch tag[0] {
		case "t":
			tags = append(tags, model.Tag{Type: "hashtag", Name: "#" + tag[1]})
		case "p":
			mentions = append(mentions, tag[1])
		}
	}
	raw, _ := json.Marshal(ev.Event)
	return &adapter.RemotePost{
		Protocol:           model.ProtocolNostr,
		ObjectID:           ev.ID,
		Author:             *profile,
		Content:            ev.Content,
		Visibility:         model.VisibilityPublic,
		CreatedAt:          time.Unix(int64(ev.CreatedAt), 0).UTC(),
		InReplyTo:          replyTargetFromTags(ev.Tags),
		Tags:               tags,
		Mentions:           mentions,
		SignatureReference: ev.Sig,
		Raw:                raw,
	}, nil
}

// VerifyOwnership implements nostr-signature proofs: proof.Signature must be a
// signed Nostr event (JSON) whose pubkey matches the identifier resolved via
// npub/nprofile/hex/NIP-05, whose content equals proof.Challenge, and whose
// timestamp is within 10 minutes.
func (a *Adapter) VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error {
	if proof.Method != "nostr-signature" {
		return fmt.Errorf("nostr: unsupported proof method %q", proof.Method)
	}
	challenge := strings.TrimSpace(proof.Challenge)
	if len(challenge) < proofMinLength {
		return fmt.Errorf("nostr: challenge must be at least %d characters", proofMinLength)
	}
	expected, err := a.IdentityPubKeyHex(ctx, identifier)
	if err != nil {
		return fmt.Errorf("nostr: resolve identity: %w", err)
	}
	var ev gonostr.Event
	if err := json.Unmarshal([]byte(proof.Signature), &ev); err != nil {
		return fmt.Errorf("nostr: proof signature must be a signed Nostr event JSON: %w", err)
	}
	ok, err := ev.CheckSignature()
	if err != nil || !ok {
		return fmt.Errorf("nostr: invalid event signature in ownership proof")
	}
	if !strings.EqualFold(ev.PubKey, expected) {
		return fmt.Errorf("nostr: signing pubkey does not match the linked identity")
	}
	if ev.Content != challenge {
		return fmt.Errorf("nostr: signed event content does not match the challenge")
	}
	skew := a.now().Sub(time.Unix(int64(ev.CreatedAt), 0))
	if skew < 0 {
		skew = -skew
	}
	if skew > proofMaxSkew {
		return fmt.Errorf("nostr: proof event is too old or from the future")
	}
	return nil
}

// ParseSignedEventInfo validates a client-signed event and returns its ID and
// author pubkey.
func (a *Adapter) ParseSignedEventInfo(raw []byte) (eventID, pubkey string, err error) {
	ev, err := ParseSignedEvent(raw)
	if err != nil {
		return "", "", err
	}
	return ev.ID, ev.PubKey, nil
}

// ParseSignedEvent parses and verifies the event ID and Schnorr signature.
func ParseSignedEvent(raw []byte) (*gonostr.Event, error) {
	var ev gonostr.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, fmt.Errorf("nostr: invalid event JSON: %w", err)
	}
	if ev.ID == "" || ev.PubKey == "" || ev.Sig == "" {
		return nil, fmt.Errorf("nostr: event is missing id, pubkey or sig")
	}
	ok, err := ev.CheckSignature()
	if err != nil || !ok {
		return nil, fmt.Errorf("nostr: invalid event id or signature")
	}
	return &ev, nil
}

// PublishSignedEvent validates a client-signed event and broadcasts it to all
// configured relays.
func (a *Adapter) PublishSignedEvent(ctx context.Context, raw []byte) (*PublishReport, error) {
	ev, err := ParseSignedEvent(raw)
	if err != nil {
		return nil, err
	}
	relays := a.Relays()
	if a.pool == nil || len(relays) == 0 {
		return nil, fmt.Errorf("%w: no Nostr relays configured", adapter.ErrNotImplemented)
	}
	report := &PublishReport{EventID: ev.ID}
	for res := range a.pool.PublishMany(ctx, relays, *ev) {
		if res.Error != nil {
			report.RejectedRelays = append(report.RejectedRelays, res.RelayURL)
		} else {
			report.AcceptedRelays = append(report.AcceptedRelays, res.RelayURL)
		}
	}
	if len(report.AcceptedRelays) == 0 {
		return report, fmt.Errorf("nostr: no relay accepted event %s", ev.ID)
	}
	return report, nil
}

// PublishSignedEventInfo broadcasts a signed event and returns the number of
// accepting relays.
func (a *Adapter) PublishSignedEventInfo(ctx context.Context, raw []byte) (accepted, total int, err error) {
	report, err := a.PublishSignedEvent(ctx, raw)
	if report == nil {
		return 0, 0, err
	}
	return len(report.AcceptedRelays), len(report.AcceptedRelays) + len(report.RejectedRelays), err
}

// queryAll runs filter against each configured relay in parallel with a
// per-relay timeout and returns deduplicated, signature-verified events. Running
// relays concurrently prevents one slow or unreachable relay from blocking
// ingestion from the others.
func (a *Adapter) queryAll(ctx context.Context, filter gonostr.Filter) []*gonostr.RelayEvent {
	urls := a.Relays()
	results := make([][]*gonostr.RelayEvent, len(urls))
	var wg sync.WaitGroup
	for i, relayURL := range urls {
		wg.Add(1)
		go func(i int, relayURL string) {
			defer wg.Done()
			relay, err := a.pool.EnsureRelay(relayURL)
			if err != nil {
				return
			}
			queryCtx, cancel := context.WithTimeout(ctx, relayQueryTimeout)
			defer cancel()
			events, err := relay.QuerySync(queryCtx, filter)
			if err != nil {
				return
			}
			for _, ev := range events {
				if ev == nil {
					continue
				}
				if ok, err := ev.CheckSignature(); err != nil || !ok {
					continue
				}
				results[i] = append(results[i], &gonostr.RelayEvent{Event: ev, Relay: relay})
			}
		}(i, relayURL)
	}
	wg.Wait()
	seen := make(map[string]bool)
	out := make([]*gonostr.RelayEvent, 0)
	for _, batch := range results {
		for _, ie := range batch {
			if seen[ie.Event.ID] {
				continue
			}
			seen[ie.Event.ID] = true
			out = append(out, ie)
		}
	}
	return out
}

// FetchContactList returns the pubkeys in the latest kind 3 contact list.
func (a *Adapter) FetchContactList(ctx context.Context, identifier string) ([]string, error) {
	pubkey, err := a.IdentityPubKeyHex(ctx, identifier)
	if err != nil {
		return nil, err
	}
	ev, err := a.querySingle(ctx, gonostr.Filter{
		Kinds:   []int{3},
		Authors: []string{pubkey},
		Limit:   1,
	})
	if err != nil {
		if errors.Is(err, adapter.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, tag := range ev.Tags {
		if len(tag) >= 2 && tag[0] == "p" && gonostr.IsValid32ByteHex(tag[1]) && !seen[tag[1]] {
			seen[tag[1]] = true
			out = append(out, tag[1])
		}
	}
	return out, nil
}

// FetchNotesByAuthors fetches recent kind 1 notes authored by the given
// pubkeys (since the given time, up to limit).
func (a *Adapter) FetchNotesByAuthors(ctx context.Context, authors []string, since time.Time, limit int) ([]*adapter.RemotePost, error) {
	if len(authors) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	filter := gonostr.Filter{
		Kinds:   []int{gonostr.KindTextNote},
		Authors: authors,
		Limit:   limit,
	}
	if !since.IsZero() {
		ts := gonostr.Timestamp(since.Unix())
		filter.Since = &ts
	}
	return a.remoteNotes(ctx, a.queryAll(ctx, filter), false), nil
}

// FetchRecentNotes fetches recent public kind 1 notes from all configured
// relays without restricting authors. It is used for global relay sync when
// the instance has no linked Nostr identity. Obvious encrypted/base64 spam
// events are skipped because some relays carry kind 1 garbage alongside notes.
func (a *Adapter) FetchRecentNotes(ctx context.Context, since time.Time, limit int) ([]*adapter.RemotePost, error) {
	if limit <= 0 {
		limit = 50
	}
	filter := gonostr.Filter{
		Kinds: []int{gonostr.KindTextNote},
		Limit: limit,
	}
	if !since.IsZero() {
		ts := gonostr.Timestamp(since.Unix())
		filter.Since = &ts
	}
	return a.remoteNotes(ctx, a.queryAll(ctx, filter), true), nil
}

func looksLikeSpamNote(content string) bool {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "{") && strings.Contains(lower, `"iv"`) && strings.Contains(lower, `"ct"`) {
		return true
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return false
	}
	if len(trimmed) < 24 {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	return err == nil && len(decoded) >= 16
}

func (a *Adapter) remoteNotes(ctx context.Context, events []*gonostr.RelayEvent, skipSpam bool) []*adapter.RemotePost {
	pubkeys := make([]string, 0)
	seenPub := make(map[string]bool)
	for _, ie := range events {
		if ie == nil || ie.Event == nil {
			continue
		}
		if skipSpam && looksLikeSpamNote(ie.Event.Content) {
			continue
		}
		if !seenPub[ie.Event.PubKey] {
			seenPub[ie.Event.PubKey] = true
			pubkeys = append(pubkeys, ie.Event.PubKey)
		}
	}
	profiles := a.fetchProfiles(ctx, pubkeys)
	out := make([]*adapter.RemotePost, 0, len(events))
	for _, ie := range events {
		ev := ie.Event
		if ev == nil {
			continue
		}
		if skipSpam && looksLikeSpamNote(ev.Content) {
			continue
		}
		profile := profiles[ev.PubKey]
		if profile == nil {
			profile = &adapter.RemoteProfile{Protocol: model.ProtocolNostr, ID: ev.PubKey, Handle: encodeNpub(ev.PubKey)}
			profiles[ev.PubKey] = profile
		}
		tags := make([]model.Tag, 0)
		var mentions []string
		for _, tag := range ev.Tags {
			if len(tag) < 2 || tag[1] == "" {
				continue
			}
			switch tag[0] {
			case "t":
				tags = append(tags, model.Tag{Type: "hashtag", Name: "#" + tag[1]})
			case "p":
				mentions = append(mentions, tag[1])
			}
		}
		raw, _ := json.Marshal(ev)
		out = append(out, &adapter.RemotePost{
			Protocol:           model.ProtocolNostr,
			ObjectID:           ev.ID,
			Author:             *profile,
			Content:            ev.Content,
			Visibility:         model.VisibilityPublic,
			CreatedAt:          time.Unix(int64(ev.CreatedAt), 0).UTC(),
			InReplyTo:          replyTargetFromTags(ev.Tags),
			Tags:               tags,
			Mentions:           mentions,
			SignatureReference: ev.Sig,
			Raw:                raw,
		})
	}
	return out
}

// Engagement is a kind 6 repost or kind 7 reaction event targeting a note.
type Engagement struct {
	EventID   string
	AuthorID  string
	Content   string
	EmojiURL  string
	CreatedAt time.Time
}

// FetchReactions returns kind 7 reaction events for a note.
func (a *Adapter) FetchReactions(ctx context.Context, noteID string) ([]Engagement, error) {
	return a.fetchEngagements(ctx, gonostr.KindReaction, noteID)
}

// FetchReposts returns kind 6 repost events for a note.
func (a *Adapter) FetchReposts(ctx context.Context, noteID string) ([]Engagement, error) {
	return a.fetchEngagements(ctx, gonostr.KindRepost, noteID)
}

func (a *Adapter) fetchEngagements(ctx context.Context, kind int, noteID string) ([]Engagement, error) {
	events := a.queryAll(ctx, gonostr.Filter{
		Kinds: []int{kind},
		Tags:  gonostr.TagMap{"e": []string{noteID}},
	})
	out := make([]Engagement, 0, len(events))
	for _, ie := range events {
		ev := ie.Event
		emojiURL := ""
		short := strings.Trim(strings.TrimSpace(ev.Content), ":")
		for _, tag := range ev.Tags {
			if len(tag) >= 3 && tag[0] == "emoji" && short != "" && strings.Trim(tag[1], ":") == short {
				emojiURL = strings.TrimSpace(tag[2])
				break
			}
		}
		out = append(out, Engagement{
			EventID:   ev.ID,
			AuthorID:  ev.PubKey,
			Content:   ev.Content,
			EmojiURL:  emojiURL,
			CreatedAt: time.Unix(int64(ev.CreatedAt), 0).UTC(),
		})
	}
	return out, nil
}
