package nostr

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	gonostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

// BridgeKey is the persisted instance-level Nostr identity used when a local
// user has not configured their own Nostr signing key. It is an operator /
// instance credential (like the KNP instance key), never a user key.
type BridgeKey struct {
	PrivateKey string    `json:"private_key"`
	PublicKey  string    `json:"public_key"`
	Npub       string    `json:"npub"`
	CreatedAt  time.Time `json:"created_at"`
}

// GenerateBridgeKey creates a new random secp256k1/schnorr Nostr key pair.
func GenerateBridgeKey() (BridgeKey, error) {
	priv := gonostr.GeneratePrivateKey()
	if priv == "" {
		return BridgeKey{}, fmt.Errorf("nostr: failed to generate bridge key")
	}
	pub, err := gonostr.GetPublicKey(priv)
	if err != nil {
		return BridgeKey{}, fmt.Errorf("nostr: derive bridge public key: %w", err)
	}
	npub, _ := nip19.EncodePublicKey(pub)
	return BridgeKey{
		PrivateKey: strings.ToLower(priv),
		PublicKey:  strings.ToLower(pub),
		Npub:       npub,
		CreatedAt:  time.Now().UTC(),
	}, nil
}

func validBridgeKey(key BridgeKey) bool {
	priv := strings.ToLower(strings.TrimSpace(key.PrivateKey))
	if !gonostr.IsValid32ByteHex(priv) {
		return false
	}
	pub, err := gonostr.GetPublicKey(priv)
	if err != nil {
		return false
	}
	if key.PublicKey != "" && !strings.EqualFold(key.PublicKey, pub) {
		return false
	}
	return true
}

// LoadOrCreateBridgeKey loads the instance Nostr bridge key from path or
// creates and persists a new one. An empty path generates an ephemeral key.
func LoadOrCreateBridgeKey(path string) (BridgeKey, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return GenerateBridgeKey()
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		var key BridgeKey
		if json.Unmarshal(raw, &key) != nil || !validBridgeKey(key) {
			return BridgeKey{}, fmt.Errorf("nostr: invalid bridge key file %s", path)
		}
		key.PrivateKey = strings.ToLower(strings.TrimSpace(key.PrivateKey))
		key.PublicKey = strings.ToLower(strings.TrimSpace(key.PublicKey))
		if key.PublicKey == "" {
			key.PublicKey, _ = gonostr.GetPublicKey(key.PrivateKey)
		}
		if key.Npub == "" {
			key.Npub, _ = nip19.EncodePublicKey(key.PublicKey)
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return BridgeKey{}, fmt.Errorf("nostr: read bridge key file %s: %w", path, err)
	}
	key, err := GenerateBridgeKey()
	if err != nil {
		return BridgeKey{}, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return BridgeKey{}, fmt.Errorf("nostr: create bridge key directory: %w", err)
		}
	}
	encoded, err := json.MarshalIndent(key, "", "  ")
	if err != nil {
		return BridgeKey{}, err
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
		return BridgeKey{}, fmt.Errorf("nostr: write bridge key file %s: %w", path, err)
	}
	return key, nil
}

// SetBridgePrivateKey installs the instance bridge signing key. The key stays
// in server memory; it is used only for posts by users without their own
// Nostr identity.
func (a *Adapter) SetBridgePrivateKey(privHex string) error {
	priv := strings.ToLower(strings.TrimSpace(privHex))
	if priv == "" {
		a.bridgeMu.Lock()
		a.bridgePriv, a.bridgePub = "", ""
		a.bridgeMu.Unlock()
		return nil
	}
	if !gonostr.IsValid32ByteHex(priv) {
		return fmt.Errorf("nostr: invalid bridge private key")
	}
	pub, err := gonostr.GetPublicKey(priv)
	if err != nil {
		return fmt.Errorf("nostr: derive bridge public key: %w", err)
	}
	a.bridgeMu.Lock()
	a.bridgePriv = priv
	a.bridgePub = strings.ToLower(pub)
	a.bridgeMu.Unlock()
	return nil
}

// BridgeInfo returns the configured instance Nostr bridge public identity.
func (a *Adapter) BridgeInfo() (configured bool, pubkey, npub string) {
	a.bridgeMu.RLock()
	pub := a.bridgePub
	priv := a.bridgePriv
	a.bridgeMu.RUnlock()
	if priv == "" || pub == "" {
		return false, "", ""
	}
	npub, _ = nip19.EncodePublicKey(pub)
	return true, pub, npub
}

// PublishBridgeDeletion signs a NIP-09 kind 5 deletion event for eventIDs
// with the instance bridge key and broadcasts it to the relay pool.
func (a *Adapter) PublishBridgeDeletion(ctx context.Context, eventIDs []string) (eventID string, accepted, total int, err error) {
	a.bridgeMu.RLock()
	priv := a.bridgePriv
	pub := a.bridgePub
	a.bridgeMu.RUnlock()
	if priv == "" || pub == "" {
		return "", 0, 0, fmt.Errorf("%w: Nostr bridge key is not configured", adapter.ErrNotImplemented)
	}
	ids := make([]string, 0, len(eventIDs))
	for _, id := range eventIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "", 0, 0, fmt.Errorf("%w: no event IDs to delete", adapter.ErrInvalidInput)
	}
	tags := make(gonostr.Tags, 0, len(ids)+1)
	for _, id := range ids {
		tags = append(tags, gonostr.Tag{"e", id})
	}
	tags = append(tags, gonostr.Tag{"k", "1"})
	ev := gonostr.Event{
		Kind:      gonostr.KindDeletion,
		Content:   "deleted from KNOTIA",
		CreatedAt: gonostr.Timestamp(a.now().Unix()),
		Tags:      tags,
		PubKey:    pub,
	}
	if err := ev.Sign(priv); err != nil {
		return "", 0, 0, fmt.Errorf("nostr: sign bridge deletion: %w", err)
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return "", 0, 0, fmt.Errorf("nostr: encode bridge deletion: %w", err)
	}
	report, err := a.PublishSignedEvent(ctx, raw)
	if report == nil {
		return ev.ID, 0, 0, err
	}
	acceptedCount := len(report.AcceptedRelays)
	totalCount := acceptedCount + len(report.RejectedRelays)
	return ev.ID, acceptedCount, totalCount, err
}

// PublishBridgeNote signs a kind 1 note with the instance bridge key and
// broadcasts it to the configured relays. It never uses or stores user keys.
func (a *Adapter) PublishBridgeNote(ctx context.Context, content string, tags [][]string) (*PublishReport, error) {
	a.bridgeMu.RLock()
	priv := a.bridgePriv
	pub := a.bridgePub
	a.bridgeMu.RUnlock()
	if priv == "" || pub == "" {
		return nil, fmt.Errorf("%w: Nostr bridge key is not configured", adapter.ErrNotImplemented)
	}
	ev := gonostr.Event{
		Kind:      gonostr.KindTextNote,
		Content:   content,
		CreatedAt: gonostr.Timestamp(a.now().Unix()),
		Tags:      make(gonostr.Tags, 0, len(tags)),
		PubKey:    pub,
	}
	for _, tag := range tags {
		if len(tag) == 0 {
			continue
		}
		ev.Tags = append(ev.Tags, append([]string(nil), tag...))
	}
	if err := ev.Sign(priv); err != nil {
		return nil, fmt.Errorf("nostr: sign bridge note: %w", err)
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("nostr: encode bridge note: %w", err)
	}
	return a.PublishSignedEvent(ctx, raw)
}
