package knp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestKeyRotationDocumentGraceAndOldKeyVerification(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	var svc *Service
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(svc.KeyDocument())
	}))
	defer srv.Close()
	keyID := srv.URL + "/knp/v1/keys/main"

	path := filepath.Join(t.TempDir(), "knp-key.json")
	oldKey, err := LoadOrCreateKey(path, keyID)
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	st := store.NewMemory()
	svc = NewService(st, oldKey, "example.test", "https://example.test", clock, nil)
	svc.SetKeyFile(path)

	rot, err := svc.RotateKey(time.Hour)
	if err != nil {
		t.Fatalf("RotateKey: %v", err)
	}
	if rot.PublicKey == oldKey.PublicKey || rot.PreviousKeys != 1 || !rot.GraceUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("rotation = %+v", rot)
	}

	// The key file persists the new active key and the previous key.
	reloaded, err := LoadOrCreateKey(path, keyID)
	if err != nil {
		t.Fatalf("reload key file: %v", err)
	}
	if reloaded.PublicKey != rot.PublicKey || len(reloaded.PreviousKeys) != 1 {
		t.Fatalf("reloaded key = %+v", reloaded)
	}
	if reloaded.PreviousKeys[0].PublicKey != oldKey.PublicKey || !reloaded.PreviousKeys[0].ValidUntil.Equal(now.Add(time.Hour)) {
		t.Errorf("reloaded previous key = %+v", reloaded.PreviousKeys[0])
	}

	// A request and activity signed with the retired key still verify during
	// the grace period via the key document's previousKeys.
	act, err := NewActivity(ActivityCreate, "urn:knotia:user:remote", map[string]any{"hello": "world"}, nil, now)
	if err != nil {
		t.Fatalf("NewActivity: %v", err)
	}
	if err := SignActivity(oldKey, act); err != nil {
		t.Fatalf("SignActivity: %v", err)
	}
	body, _ := json.Marshal(act)
	req := httptest.NewRequest(http.MethodPost, "/knp/v1/inbox", bytes.NewReader(body))
	req.Host = "example.test"
	req.Header.Set("Content-Type", "application/json")
	if err := SignRequest(req, body, oldKey, now); err != nil {
		t.Fatalf("SignRequest: %v", err)
	}
	client := NewClient(reloaded, clock)
	ctx := context.Background()
	keys, err := client.ResolveKeys(ctx, keyID)
	if err != nil || len(keys) != 2 || keys[0] != rot.PublicKey || keys[1] != oldKey.PublicKey {
		t.Fatalf("ResolveKeys = %v err=%v", keys, err)
	}
	if err := VerifyRequest(ctx, req, body, client, now); err != nil {
		t.Errorf("VerifyRequest with retired key during grace: %v", err)
	}
	if err := VerifyActivitySignature(ctx, act, client); err != nil {
		t.Errorf("VerifyActivitySignature with retired key during grace: %v", err)
	}

	// After the grace period the retired key is no longer published or valid.
	now = now.Add(2 * time.Hour)
	if doc := svc.KeyDocument(); len(doc.PreviousKeys) != 0 || doc.PublicKey != rot.PublicKey {
		t.Errorf("key document after grace = %+v", doc)
	}
	client.RefreshKey(keyID)
	keys, err = client.ResolveKeys(ctx, keyID)
	if err != nil || len(keys) != 1 || keys[0] != rot.PublicKey {
		t.Fatalf("ResolveKeys after grace = %v err=%v", keys, err)
	}
	if err := VerifyRequest(ctx, req, body, client, now); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("VerifyRequest after grace err = %v, want ErrInvalidSignature", err)
	}
	if err := VerifyActivitySignature(ctx, act, client); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("VerifyActivitySignature after grace err = %v, want ErrInvalidSignature", err)
	}
}
