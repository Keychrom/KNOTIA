package nostr_test

import (
	"testing"

	"github.com/knotia-project/knotia/adapters/nostr"
)

func TestSetRelaysDynamic(t *testing.T) {
	a := nostr.NewWithOptions([]string{"wss://one.example"}, nil, nil)
	if got := a.Relays(); len(got) != 1 || got[0] != "wss://one.example" {
		t.Fatalf("initial relays = %v", got)
	}
	a.SetRelays([]string{"wss://two.example", " wss://two.example ", "", "wss://three.example"})
	got := a.Relays()
	if len(got) != 2 || got[0] != "wss://two.example" || got[1] != "wss://three.example" {
		t.Fatalf("updated relays = %v", got)
	}
	// Callers get a copy; mutating it does not affect the adapter.
	got[0] = "wss://mutated.example"
	if a.Relays()[0] != "wss://two.example" {
		t.Errorf("Relays returned internal slice")
	}
	a.SetRelays(nil)
	if got := a.Relays(); len(got) != 0 {
		t.Errorf("empty relays = %v", got)
	}
}
