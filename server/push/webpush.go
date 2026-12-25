// Package push implements Web Push delivery (RFC 8030 / RFC 8291 aes128gcm
// payload encryption and RFC 8292 VAPID authentication) using only the Go
// standard library.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

const (
	recordSize     = 4096
	headerSize     = 16 + 4 + 1 + 65 // salt + rs + idlen + as_public
	maxPayloadSize = 3800            // keep single-record payloads below recordSize
)

// GenerateVAPIDKeys returns a new P-256 VAPID key pair encoded as unpadded
// base64url strings (public: uncompressed point, private: 32-byte scalar).
func GenerateVAPIDKeys() (publicKey, privateKey string, err error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		base64.RawURLEncoding.EncodeToString(priv.Bytes()), nil
}

func decodeBase64URL(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty value")
	}
	if out, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return out, nil
	}
	return base64.URLEncoding.DecodeString(s)
}

// ValidateSubscriptionKeys checks that p256dh is an uncompressed P-256 public
// key and auth is a 16-byte secret.
func ValidateSubscriptionKeys(p256dh, auth string) error {
	uaBytes, err := decodeBase64URL(p256dh)
	if err != nil {
		return fmt.Errorf("invalid p256dh: %w", err)
	}
	if _, err := ecdh.P256().NewPublicKey(uaBytes); err != nil {
		return fmt.Errorf("invalid p256dh key: %w", err)
	}
	authBytes, err := decodeBase64URL(auth)
	if err != nil {
		return fmt.Errorf("invalid auth secret: %w", err)
	}
	if len(authBytes) != 16 {
		return fmt.Errorf("invalid auth secret length %d (want 16)", len(authBytes))
	}
	return nil
}

func parseVAPIDPrivate(raw string) (*ecdsa.PrivateKey, []byte, error) {
	keyBytes, err := decodeBase64URL(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid VAPID private key: %w", err)
	}
	if len(keyBytes) != 32 {
		return nil, nil, fmt.Errorf("invalid VAPID private key length %d (want 32)", len(keyBytes))
	}
	curve := elliptic.P256()
	x, y := curve.ScalarBaseMult(keyBytes)
	if x == nil || y == nil {
		return nil, nil, errors.New("invalid VAPID private key")
	}
	priv := &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y},
		D:         new(big.Int).SetBytes(keyBytes),
	}
	return priv, keyBytes, nil
}

func vapidAuthorization(endpoint, subject, privateKey, publicKey string, now time.Time) (string, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("invalid push endpoint")
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		subject = "mailto:admin@localhost"
	}
	if !strings.HasPrefix(subject, "mailto:") && !strings.HasPrefix(subject, "https://") {
		subject = "https://" + strings.TrimPrefix(strings.TrimPrefix(subject, "http://"), "//")
	}
	priv, privBytes, err := parseVAPIDPrivate(privateKey)
	if err != nil {
		return "", err
	}
	pub := strings.TrimSpace(publicKey)
	if pub == "" {
		ecPriv, err := ecdh.P256().NewPrivateKey(privBytes)
		if err != nil {
			return "", fmt.Errorf("invalid VAPID private key: %w", err)
		}
		pub = base64.RawURLEncoding.EncodeToString(ecPriv.PublicKey().Bytes())
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{
		Aud: u.Scheme + "://" + u.Host,
		Exp: now.Add(12 * time.Hour).Unix(),
		Sub: subject,
	})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(claims)
	signingInput := header + "." + payload
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	token := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	return "vapid t=" + token + ", k=" + pub, nil
}

// encryptPayload builds an aes128gcm RFC 8291 body for one push record.
func encryptPayload(payload []byte, p256dh, authSecret string) ([]byte, error) {
	if len(payload) == 0 {
		return nil, errors.New("push payload is empty")
	}
	if len(payload) > maxPayloadSize {
		return nil, fmt.Errorf("push payload too large (%d bytes, max %d)", len(payload), maxPayloadSize)
	}
	uaBytes, err := decodeBase64URL(p256dh)
	if err != nil {
		return nil, fmt.Errorf("invalid p256dh: %w", err)
	}
	authBytes, err := decodeBase64URL(authSecret)
	if err != nil {
		return nil, fmt.Errorf("invalid auth secret: %w", err)
	}
	if len(authBytes) != 16 {
		return nil, fmt.Errorf("invalid auth secret length %d (want 16)", len(authBytes))
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaBytes)
	if err != nil {
		return nil, fmt.Errorf("invalid p256dh key: %w", err)
	}
	asPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPubBytes := asPriv.PublicKey().Bytes()
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, fmt.Errorf("derive shared secret: %w", err)
	}
	keyInfo := make([]byte, 0, 14+len(uaBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, []byte("WebPush: info\x00")...)
	keyInfo = append(keyInfo, uaBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdf.Key(sha256.New, shared, authBytes, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plaintext := make([]byte, 0, len(payload)+1)
	plaintext = append(plaintext, payload...)
	plaintext = append(plaintext, 0x02) // final record delimiter
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	out := make([]byte, 0, headerSize+len(ciphertext))
	out = append(out, salt...)
	var rs [4]byte
	binary.BigEndian.PutUint32(rs[:], recordSize)
	out = append(out, rs[:]...)
	out = append(out, byte(len(asPubBytes)))
	out = append(out, asPubBytes...)
	out = append(out, ciphertext...)
	return out, nil
}

// Result is the outcome of sending one Web Push message.
type Result struct {
	OK         bool
	StatusCode int
	Gone       bool
	Err        error
}

// Send encrypts payload and POSTs it to the subscription endpoint with VAPID
// authentication. A nil client uses a 10-second timeout HTTP client.
func Send(ctx context.Context, client *http.Client, sub model.PushSubscription, payload []byte, subject, privateKey, publicKey string) Result {
	body, err := encryptPayload(payload, sub.P256DH, sub.Auth)
	if err != nil {
		return Result{Err: err}
	}
	auth, err := vapidAuthorization(sub.Endpoint, subject, privateKey, publicKey, time.Now())
	if err != nil {
		return Result{Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Err: err}
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "normal")
	req.Header.Set("Authorization", auth)
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{Err: err}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	res := Result{StatusCode: resp.StatusCode}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		res.OK = true
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		res.Gone = true
		res.Err = fmt.Errorf("push subscription is no longer valid (HTTP %d)", resp.StatusCode)
	default:
		res.Err = fmt.Errorf("push endpoint returned HTTP %d", resp.StatusCode)
	}
	return res
}
