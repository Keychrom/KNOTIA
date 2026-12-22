// Package knp implements the KNOTIA Network Protocol (KNP) v0.1: instance
// discovery, instance keys, signed activities and instance-to-instance
// delivery.
package knp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// PreviousKey is a retired instance public key that remains valid for
// verification until ValidUntil during a rotation grace period.
type PreviousKey struct {
	PublicKey  string    `json:"publicKey"`
	ValidUntil time.Time `json:"validUntil"`
}

// Key is an instance signing key. KeyID is the URL under which the public key
// is published (see specifications/federation/authentication.md).
type Key struct {
	KeyID        string        `json:"keyId"`
	PublicKey    string        `json:"publicKey"`
	PrivateKey   string        `json:"privateKey,omitempty"`
	PreviousKeys []PreviousKey `json:"previousKeys,omitempty"`

	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// ValidPreviousKeys returns unexpired previous public keys at time now.
func (k *Key) ValidPreviousKeys(now time.Time) []PreviousKey {
	if k == nil {
		return nil
	}
	out := make([]PreviousKey, 0, len(k.PreviousKeys))
	for _, prev := range k.PreviousKeys {
		if prev.PublicKey != "" && prev.PublicKey != k.PublicKey && prev.ValidUntil.After(now) {
			out = append(out, prev)
		}
	}
	return out
}

// NewKey generates a new Ed25519 instance key.
func NewKey(keyID string) (*Key, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("knp: generate key: %w", err)
	}
	return &Key{
		KeyID:      keyID,
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
		PrivateKey: base64.StdEncoding.EncodeToString(priv),
		priv:       priv,
		pub:        pub,
	}, nil
}

// LoadOrCreateKey loads an instance key from path, or generates and persists a
// new one (mode 0600) when the file does not exist. An empty path keeps the key
// in memory only.
func LoadOrCreateKey(path, keyID string) (*Key, error) {
	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			var rec Key
			if err := json.Unmarshal(data, &rec); err != nil {
				return nil, fmt.Errorf("knp: parse key file %s: %w", path, err)
			}
			rec.KeyID = keyID
			if err := rec.restore(); err != nil {
				return nil, err
			}
			return &rec, nil
		case !errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("knp: read key file %s: %w", path, err)
		}
	}

	key, err := NewKey(keyID)
	if err != nil {
		return nil, err
	}
	if path != "" {
		if err := writeKeyFile(path, key); err != nil {
			return nil, err
		}
	}
	return key, nil
}

// writeKeyFile atomically persists key (private key included) with mode 0600.
func writeKeyFile(path string, key *Key) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("knp: create key directory: %w", err)
		}
	}
	data, err := json.MarshalIndent(key, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("knp: write key file %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("knp: replace key file %s: %w", path, err)
	}
	return nil
}

func (k *Key) restore() error {
	privRaw, err := base64.StdEncoding.DecodeString(k.PrivateKey)
	if err != nil {
		return fmt.Errorf("knp: decode private key: %w", err)
	}
	if len(privRaw) != ed25519.PrivateKeySize {
		return fmt.Errorf("knp: invalid private key size %d", len(privRaw))
	}
	k.priv = ed25519.PrivateKey(privRaw)
	k.pub = k.priv.Public().(ed25519.PublicKey)
	k.PublicKey = base64.StdEncoding.EncodeToString(k.pub)
	return nil
}

// Ready reports whether the key has a usable private key.
func (k *Key) Ready() bool {
	return k != nil && len(k.priv) == ed25519.PrivateKeySize
}

// Sign returns the Ed25519 signature of msg.
func (k *Key) Sign(msg []byte) []byte {
	return ed25519.Sign(k.priv, msg)
}

// SignBase64 returns the base64-encoded Ed25519 signature of msg.
func (k *Key) SignBase64(msg []byte) string {
	return base64.StdEncoding.EncodeToString(k.Sign(msg))
}

// ParsePublicKey decodes a base64 raw Ed25519 public key.
func ParsePublicKey(b64 string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("knp: decode public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("knp: invalid public key size %d", len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

// VerifyBase64 verifies a base64 Ed25519 signature against a base64 public key.
func VerifyBase64(publicKeyB64 string, msg []byte, sigB64 string) error {
	pub, err := ParsePublicKey(publicKeyB64)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return fmt.Errorf("%w: decode signature: %v", ErrInvalidSignature, err)
	}
	if !ed25519.Verify(pub, msg, sig) {
		return ErrInvalidSignature
	}
	return nil
}
