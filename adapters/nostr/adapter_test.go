package nostr_test

import (
	"context"
	"testing"

	"github.com/knotia-project/knotia/adapters/nostr"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func TestDecodeNpub(t *testing.T) {
	// Published NIP-19 test vector for public key
	// 3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d.
	const npub = "npub180cvv07tjdrrgpa0j7j7tmnyl2yr6yr7l8j4s3evf6u64th6gkwsyjh6w6"
	hexKey, err := nostr.DecodeNpub(npub)
	if err != nil {
		t.Fatalf("DecodeNpub: %v", err)
	}
	want := "3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d"
	if hexKey != want {
		t.Errorf("hex = %s, want %s", hexKey, want)
	}

	if _, err := nostr.DecodeNpub("npub180cvv07tjdrrgpa0j7j7tmnyl2yr6yr7l8j4s3evf6u64th6gkwsyjh6w7"); err == nil {
		t.Errorf("expected checksum error for corrupted npub")
	}
	if _, err := nostr.DecodeNpub("nsec1notanpub"); err == nil {
		t.Errorf("expected error for non-npub HRP")
	}
}

func TestCapabilitiesAndVisibility(t *testing.T) {
	a := nostr.New()
	if a.Protocol() != model.ProtocolNostr {
		t.Errorf("protocol = %q", a.Protocol())
	}
	caps, err := a.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if len(caps.Visibilities) != 1 || caps.Visibilities[0] != model.VisibilityPublic {
		t.Errorf("visibilities = %v, want [public]", caps.Visibilities)
	}
	if caps.Level("publish") != "full" {
		t.Errorf("publish = %q", caps.Level("publish"))
	}
	if _, err := a.Publish(context.Background(), adapter.PublishRequest{}); err == nil {
		t.Errorf("expected ErrNotImplemented from Publish")
	}
}
