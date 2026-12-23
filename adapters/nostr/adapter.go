// Package nostr implements the KNOTIA adapter for Nostr: relay pool reads,
// client-signed event publishing, NIP-05 resolution and ownership proofs.
package nostr

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	gonostr "github.com/nbd-wtf/go-nostr"
)

// DefaultRelays are used when no relay list is configured.
var DefaultRelays = []string{
	"wss://relay.damus.io",
	"wss://nos.lol",
	"wss://relay.nostr.band",
}

// Adapter implements adapter.Adapter for Nostr.
type Adapter struct {
	relayMu sync.RWMutex
	relays  []string
	client  *http.Client
	now     func() time.Time
	pool    *gonostr.SimplePool

	bridgeMu   sync.RWMutex
	bridgePriv string
	bridgePub  string
}

var _ adapter.Adapter = (*Adapter)(nil)

// New returns a Nostr adapter using DefaultRelays.
func New() *Adapter { return NewWithOptions(DefaultRelays, nil, nil) }

// NewWithOptions returns a Nostr adapter with an explicit relay list, HTTP
// client (for NIP-05 lookups) and clock.
func NewWithOptions(relays []string, client *http.Client, now func() time.Time) *Adapter {
	if len(relays) == 0 {
		relays = DefaultRelays
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	return &Adapter{
		relays: append([]string(nil), relays...),
		client: client,
		now:    now,
		pool:   gonostr.NewSimplePool(context.Background()),
	}
}

// Relays returns the configured relay URLs.
func (a *Adapter) Relays() []string {
	a.relayMu.RLock()
	defer a.relayMu.RUnlock()
	return append([]string(nil), a.relays...)
}

// SetRelays replaces the relay list at runtime (used by admin relay
// management). Subsequent reads, publishes and syncs use the new list; an
// empty list disables relay access until relays are configured.
func (a *Adapter) SetRelays(relays []string) {
	seen := make(map[string]bool, len(relays))
	out := make([]string, 0, len(relays))
	for _, relay := range relays {
		relay = strings.TrimSpace(relay)
		if relay == "" || seen[relay] {
			continue
		}
		seen[relay] = true
		out = append(out, relay)
	}
	a.relayMu.Lock()
	a.relays = out
	a.relayMu.Unlock()
}

// Protocol returns the Nostr protocol identifier.
func (a *Adapter) Protocol() model.Protocol { return model.ProtocolNostr }

// Capabilities declares Nostr target support and its limitations.
func (a *Adapter) Capabilities(ctx context.Context) (adapter.CapabilitySet, error) {
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolNostr,
		DisplayName: "Nostr",
		Supports: map[adapter.Capability]adapter.SupportLevel{
			adapter.CapFetchProfile:  adapter.SupportFull,
			adapter.CapFetchPost:     adapter.SupportFull,
			adapter.CapPublish:       adapter.SupportFull,
			adapter.CapReply:         adapter.SupportFull,
			adapter.CapFollow:        adapter.SupportPartial,
			adapter.CapLike:          adapter.SupportFull,
			adapter.CapEmojiReaction: adapter.SupportPartial,
			adapter.CapRepost:        adapter.SupportFull,
			adapter.CapQuote:         adapter.SupportPartial,
			adapter.CapEdit:          adapter.SupportUnsupported,
			adapter.CapDelete:        adapter.SupportPartial,
			adapter.CapPoll:          adapter.SupportPartial,
			adapter.CapSearch:        adapter.SupportUnsupported,
		},
		Visibilities: []model.Visibility{model.VisibilityPublic},
		Notes: map[adapter.Capability]string{
			adapter.CapEmojiReaction: "Kind 7 reactions; some clients only display '+' likes.",
			adapter.CapQuote:         "Quote posts use NIP-18/NIP-10 style tags; client support varies.",
			adapter.CapDelete:        "Kind 5 deletion requests are advisory; relays may ignore them.",
			adapter.CapPoll:          "Polls use kind 1068; not universally supported by clients/relays.",
			adapter.CapPublish:       "Notes are signed by a client-held key and broadcast via POST /api/v1/nostr/events.",
			adapter.CapReply:         "Replies are kind 1 notes with NIP-10 e tags, signed by a client-held key.",
			adapter.CapLike:          "Kind 7 '+' reactions, signed by a client-held key.",
			adapter.CapRepost:        "Kind 6 repost events, signed by a client-held key.",
			adapter.CapFetchProfile:  "Reads kind 0 metadata from the configured relay pool.",
			adapter.CapFetchPost:     "Reads kind 1 notes from the configured relay pool.",
			adapter.CapFollow:        "Follows are published as a kind 3 contact list; relay policies vary.",
		},
	}, nil
}

// The adapter write methods require server-side key custody, which KNOTIA
// rejects for Nostr. Events must be signed with a client-held key and
// broadcast via PublishSignedEvent (POST /api/v1/nostr/events).

var errClientSigned = fmt.Errorf("%w: Nostr events must be signed with a client-held key and published via POST /api/v1/nostr/events", adapter.ErrNotImplemented)

// Publish requires a client-signed event.
func (a *Adapter) Publish(ctx context.Context, req adapter.PublishRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// Follow requires a client-signed kind 3 contact list event.
func (a *Adapter) Follow(ctx context.Context, req adapter.FollowRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// Like requires a client-signed kind 7 event.
func (a *Adapter) Like(ctx context.Context, req adapter.LikeRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// React requires a client-signed kind 7 event.
func (a *Adapter) React(ctx context.Context, req adapter.ReactRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// Repost requires a client-signed kind 6 event.
func (a *Adapter) Repost(ctx context.Context, req adapter.RepostRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// Delete requires a client-signed kind 5 event.
func (a *Adapter) Delete(ctx context.Context, req adapter.DeleteRequest) (*adapter.DeliveryResult, error) {
	return nil, errClientSigned
}

// --- Identifier helpers ---

const bech32Charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

// DecodeNpub decodes a bech32 npub1... identifier into a 32-byte public key
// encoded as lowercase hex. It validates the checksum and HRP ("npub").
func DecodeNpub(npub string) (string, error) {
	hrp, data, err := bech32Decode(npub)
	if err != nil {
		return "", err
	}
	if hrp != "npub" {
		return "", fmt.Errorf("nostr: expected npub prefix, got %q", hrp)
	}
	if len(data) != 32 {
		return "", fmt.Errorf("nostr: npub payload must be 32 bytes, got %d", len(data))
	}
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 64)
	for i, b := range data {
		out[i*2] = hexDigits[b>>4]
		out[i*2+1] = hexDigits[b&0x0f]
	}
	return string(out), nil
}

// IsNostrIdentifier reports whether s looks like a Nostr bech32 identifier.
func IsNostrIdentifier(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"npub1", "nprofile1", "note1", "nevent1", "naddr1"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func bech32Decode(s string) (string, []byte, error) {
	if len(s) < 8 {
		return "", nil, fmt.Errorf("nostr: identifier too short")
	}
	if strings.ToLower(s) != s && strings.ToUpper(s) != s {
		return "", nil, fmt.Errorf("nostr: mixed case bech32 identifier")
	}
	s = strings.ToLower(s)
	pos := strings.LastIndexByte(s, '1')
	if pos < 1 || pos+7 > len(s) {
		return "", nil, fmt.Errorf("nostr: malformed bech32 identifier")
	}
	hrp := s[:pos]
	values := make([]byte, 0, len(s)-pos-1)
	for i := pos + 1; i < len(s); i++ {
		idx := strings.IndexByte(bech32Charset, s[i])
		if idx < 0 {
			return "", nil, fmt.Errorf("nostr: invalid bech32 character %q", s[i])
		}
		values = append(values, byte(idx))
	}
	if !bech32VerifyChecksum(hrp, values) {
		return "", nil, fmt.Errorf("nostr: invalid bech32 checksum")
	}
	data, err := convertBits(values[:len(values)-6], 5, 8, false)
	if err != nil {
		return "", nil, err
	}
	return hrp, data, nil
}

func bech32Polymod(values []byte) uint32 {
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ uint32(v)
		for i := 0; i < 5; i++ {
			if (top>>uint(i))&1 == 1 {
				chk ^= gen[i]
			}
		}
	}
	return chk
}

func bech32VerifyChecksum(hrp string, data []byte) bool {
	expanded := make([]byte, 0, len(hrp)*2+1+len(data))
	for i := 0; i < len(hrp); i++ {
		expanded = append(expanded, hrp[i]>>5)
	}
	expanded = append(expanded, 0)
	for i := 0; i < len(hrp); i++ {
		expanded = append(expanded, hrp[i]&31)
	}
	expanded = append(expanded, data...)
	return bech32Polymod(expanded) == 1
}

func convertBits(data []byte, fromBits, toBits uint, pad bool) ([]byte, error) {
	acc := uint32(0)
	bits := uint(0)
	maxv := uint32((1 << toBits) - 1)
	out := make([]byte, 0, len(data)*int(fromBits)/int(toBits)+1)
	for _, v := range data {
		if uint32(v)>>fromBits != 0 {
			return nil, fmt.Errorf("nostr: invalid bech32 data")
		}
		acc = (acc << fromBits) | uint32(v)
		bits += fromBits
		for bits >= toBits {
			bits -= toBits
			out = append(out, byte((acc>>bits)&maxv))
		}
	}
	if pad {
		if bits > 0 {
			out = append(out, byte((acc<<(toBits-bits))&maxv))
		}
	} else if bits >= fromBits || ((acc<<(toBits-bits))&maxv) != 0 {
		return nil, fmt.Errorf("nostr: invalid bech32 padding")
	}
	return out, nil
}
