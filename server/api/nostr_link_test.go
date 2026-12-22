package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	gonostr "github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip19"
)

func TestLinkNostrIdentityWithSignedProof(t *testing.T) {
	h, _ := newTestHandler(t)
	accountID, token, _ := registerAccount(t, h, "alice")

	sk := gonostr.GeneratePrivateKey()
	pk, err := gonostr.GetPublicKey(sk)
	if err != nil {
		t.Fatalf("GetPublicKey: %v", err)
	}
	npub, err := nip19.EncodePublicKey(pk)
	if err != nil {
		t.Fatalf("EncodePublicKey: %v", err)
	}
	const challenge = "knotia-verify-1234567890"
	ev := &gonostr.Event{Kind: 22242, PubKey: pk, CreatedAt: gonostr.Now(), Content: challenge}
	if err := ev.Sign(sk); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	raw, _ := json.Marshal(ev)

	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts/"+accountID+"/identities", map[string]any{
		"protocol":   "nostr",
		"identifier": npub,
		"proof": map[string]any{
			"method":    "nostr-signature",
			"challenge": challenge,
			"signature": string(raw),
		},
	}, token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("link nostr identity: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["verified"] != true || out["protocol"] != "nostr" || out["identifier"] != npub {
		t.Errorf("linked identity = %v", out)
	}

	// A proof whose challenge does not match the signed event is rejected.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/accounts/"+accountID+"/identities", map[string]any{
		"protocol":   "nostr",
		"identifier": npub,
		"proof": map[string]any{
			"method":    "nostr-signature",
			"challenge": "different-challenge-123456",
			"signature": string(raw),
		},
	}, token)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("mismatched challenge: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
