package nostr_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/nostr"
	gonostr "github.com/nbd-wtf/go-nostr"
)

func TestNostrBridgeKeyAndPublish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "var", "nostr-bridge-key.json")
	key, err := nostr.LoadOrCreateBridgeKey(path)
	if err != nil {
		t.Fatalf("LoadOrCreateBridgeKey: %v", err)
	}
	again, err := nostr.LoadOrCreateBridgeKey(path)
	if err != nil {
		t.Fatalf("reload bridge key: %v", err)
	}
	if key.PrivateKey == "" || key.PublicKey == "" || !strings.HasPrefix(key.Npub, "npub1") {
		t.Fatalf("bridge key = %+v", key)
	}
	if again.PrivateKey != key.PrivateKey || again.PublicKey != key.PublicKey {
		t.Errorf("bridge key was not persisted")
	}

	relay := newTestRelay(t)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	a := nostr.NewWithOptions([]string{relay.wsURL()}, nil, func() time.Time { return now })
	if configured, _, _ := a.BridgeInfo(); configured {
		t.Errorf("bridge should be unconfigured initially")
	}
	if err := a.SetBridgePrivateKey(key.PrivateKey); err != nil {
		t.Fatalf("SetBridgePrivateKey: %v", err)
	}
	configured, pubkey, npub := a.BridgeInfo()
	if !configured || pubkey != key.PublicKey || npub != key.Npub {
		t.Errorf("BridgeInfo = %v %q %q", configured, pubkey, npub)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	report, err := a.PublishBridgeNote(ctx, "hello from bridge #knotia", [][]string{
		{"client", "knotia"}, {"t", "knotia"},
	})
	if err != nil {
		t.Fatalf("PublishBridgeNote: %v", err)
	}
	if len(report.AcceptedRelays) != 1 || report.EventID == "" {
		t.Errorf("report = %+v", report)
	}
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if len(relay.events) == 0 {
		t.Fatalf("relay received no events")
	}
	ev := relay.events[len(relay.events)-1]
	if ev.Kind != gonostr.KindTextNote || ev.PubKey != key.PublicKey || ev.Content != "hello from bridge #knotia" {
		t.Errorf("published event = %+v", ev)
	}
	if ok, _ := ev.CheckSignature(); !ok {
		t.Errorf("published bridge event has invalid signature")
	}
	var hasClient, hasTag bool
	for _, tag := range ev.Tags {
		if len(tag) >= 2 && tag[0] == "client" && tag[1] == "knotia" {
			hasClient = true
		}
		if len(tag) >= 2 && tag[0] == "t" && tag[1] == "knotia" {
			hasTag = true
		}
	}
	if !hasClient || !hasTag {
		t.Errorf("event tags = %v", ev.Tags)
	}
}

func TestNostrBridgeDeletion(t *testing.T) {
	relay := newTestRelay(t)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	a := nostr.NewWithOptions([]string{relay.wsURL()}, nil, func() time.Time { return now })
	key, err := nostr.GenerateBridgeKey()
	if err != nil {
		t.Fatalf("GenerateBridgeKey: %v", err)
	}
	if err := a.SetBridgePrivateKey(key.PrivateKey); err != nil {
		t.Fatalf("SetBridgePrivateKey: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	delID, accepted, total, err := a.PublishBridgeDeletion(ctx, []string{"event-1", "event-2"})
	if err != nil {
		t.Fatalf("PublishBridgeDeletion: %v", err)
	}
	if delID == "" || accepted != 1 || total != 1 {
		t.Errorf("deletion report = id %q accepted %d total %d", delID, accepted, total)
	}
	relay.mu.Lock()
	defer relay.mu.Unlock()
	if len(relay.events) == 0 {
		t.Fatalf("relay received no events")
	}
	ev := relay.events[len(relay.events)-1]
	if ev.Kind != gonostr.KindDeletion || ev.PubKey != key.PublicKey {
		t.Errorf("deletion event = %+v", ev)
	}
	if ok, _ := ev.CheckSignature(); !ok {
		t.Errorf("deletion event signature invalid")
	}
	var hasE1, hasE2, hasK bool
	for _, tag := range ev.Tags {
		if len(tag) >= 2 && tag[0] == "e" && tag[1] == "event-1" {
			hasE1 = true
		}
		if len(tag) >= 2 && tag[0] == "e" && tag[1] == "event-2" {
			hasE2 = true
		}
		if len(tag) >= 2 && tag[0] == "k" && tag[1] == "1" {
			hasK = true
		}
	}
	if !hasE1 || !hasE2 || !hasK {
		t.Errorf("deletion event tags = %v", ev.Tags)
	}
}
