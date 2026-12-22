package knp_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/knp"
)

type staticResolver map[string]string

func (s staticResolver) ResolveKey(ctx context.Context, keyID string) (string, error) {
	if pub, ok := s[keyID]; ok {
		return pub, nil
	}
	return "", errors.New("unknown key")
}

func TestLoadOrCreateKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "knp-key.json")
	keyID := "https://instance-a.example/knp/v1/keys/main"

	first, err := knp.LoadOrCreateKey(path, keyID)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if !first.Ready() || first.PublicKey == "" || first.PrivateKey == "" {
		t.Fatalf("generated key is incomplete: %+v", first)
	}
	second, err := knp.LoadOrCreateKey(path, keyID)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	if second.PublicKey != first.PublicKey {
		t.Errorf("reloaded public key differs")
	}
	if second.KeyID != keyID {
		t.Errorf("keyID = %q, want %q", second.KeyID, keyID)
	}
}

func TestSignAndVerifyRequest(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	key, err := knp.NewKey("https://instance-a.example/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	resolver := staticResolver{key.KeyID: key.PublicKey}
	body := []byte(`{"id":"urn:knotia:activity:1","type":"Create"}`)

	newSigned := func() *http.Request {
		req, err := http.NewRequest(http.MethodPost, "https://instance-b.example/knp/v1/inbox", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if err := knp.SignRequest(req, body, key, now); err != nil {
			t.Fatalf("SignRequest: %v", err)
		}
		return req
	}

	if err := knp.VerifyRequest(context.Background(), newSigned(), body, resolver, now); err != nil {
		t.Fatalf("VerifyRequest valid: %v", err)
	}

	// Tampered body.
	if err := knp.VerifyRequest(context.Background(), newSigned(), []byte(`{"id":"urn:knotia:activity:2"}`), resolver, now); !errors.Is(err, knp.ErrDigestMismatch) {
		t.Errorf("tampered body err = %v, want ErrDigestMismatch", err)
	}
	// Stale date.
	req := newSigned()
	if err := knp.VerifyRequest(context.Background(), req, body, resolver, now.Add(knp.MaxClockSkew+time.Second)); !errors.Is(err, knp.ErrStaleRequest) {
		t.Errorf("stale date err = %v, want ErrStaleRequest", err)
	}
	// Missing signature.
	unsigned := newSigned()
	unsigned.Header.Del("Signature")
	if err := knp.VerifyRequest(context.Background(), unsigned, body, resolver, now); !errors.Is(err, knp.ErrMissingSignature) {
		t.Errorf("unsigned err = %v, want ErrMissingSignature", err)
	}
	// Wrong key.
	if err := knp.VerifyRequest(context.Background(), newSigned(), body, staticResolver{}, now); err == nil {
		t.Errorf("unknown key should fail verification")
	}
	// Tampered Signature header.
	bad := newSigned()
	bad.Header.Set("Signature", bad.Header.Get("Signature")+"x")
	if err := knp.VerifyRequest(context.Background(), bad, body, resolver, now); !errors.Is(err, knp.ErrInvalidSignature) {
		t.Errorf("tampered signature err = %v, want ErrInvalidSignature", err)
	}
}

func TestActivitySignature(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	key, err := knp.NewKey("https://instance-a.example/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	resolver := staticResolver{key.KeyID: key.PublicKey}

	act, err := knp.NewActivity(knp.ActivityLike, "urn:knotia:user:alice", knp.ObjectRef{ID: "urn:knotia:post:1"}, []string{"urn:knotia:user:bob"}, now)
	if err != nil {
		t.Fatalf("NewActivity: %v", err)
	}
	if err := knp.SignActivity(key, act); err != nil {
		t.Fatalf("SignActivity: %v", err)
	}
	if act.Signature == nil || act.Signature.KeyID != key.KeyID {
		t.Fatalf("signature not attached: %+v", act.Signature)
	}
	if err := knp.VerifyActivitySignature(context.Background(), act, resolver); err != nil {
		t.Fatalf("VerifyActivitySignature valid: %v", err)
	}

	// Tampering with the object invalidates the envelope signature.
	act.Object = []byte(`{"id":"urn:knotia:post:other"}`)
	if err := knp.VerifyActivitySignature(context.Background(), act, resolver); !errors.Is(err, knp.ErrInvalidSignature) {
		t.Errorf("tampered object err = %v, want ErrInvalidSignature", err)
	}
	// Missing signature.
	act.Signature = nil
	if err := knp.VerifyActivitySignature(context.Background(), act, resolver); !errors.Is(err, knp.ErrMissingSignature) {
		t.Errorf("missing signature err = %v, want ErrMissingSignature", err)
	}
}

func TestActivityObjectHelpers(t *testing.T) {
	act := &knp.Activity{Object: []byte(`{"id":"urn:knotia:post:1","type":"Follow"}`)}
	if act.ObjectID() != "urn:knotia:post:1" {
		t.Errorf("ObjectID = %q", act.ObjectID())
	}
	if ref := act.ObjectRef(); ref.ID != "urn:knotia:post:1" || ref.Type != "Follow" {
		t.Errorf("ObjectRef = %+v", ref)
	}
	strAct := &knp.Activity{Object: []byte(`"urn:knotia:post:2"`)}
	if strAct.ObjectID() != "urn:knotia:post:2" {
		t.Errorf("string ObjectID = %q", strAct.ObjectID())
	}
	empty := &knp.Activity{}
	if empty.ObjectID() != "" {
		t.Errorf("empty ObjectID = %q", empty.ObjectID())
	}
}
