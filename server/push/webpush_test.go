package push

import (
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
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestEncryptPayloadRoundTrip(t *testing.T) {
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate UA key: %v", err)
	}
	uaPub := uaPriv.PublicKey().Bytes()
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatalf("auth: %v", err)
	}
	payload := []byte(`{"title":"KNOTIA","body":"テスト通知","url":"/?view=notifications"}`)
	body, err := encryptPayload(payload,
		base64.RawURLEncoding.EncodeToString(uaPub),
		base64.RawURLEncoding.EncodeToString(auth))
	if err != nil {
		t.Fatalf("encryptPayload: %v", err)
	}
	if len(body) <= headerSize {
		t.Fatalf("body too short: %d", len(body))
	}
	salt := body[:16]
	if rs := binary.BigEndian.Uint32(body[16:20]); rs != recordSize {
		t.Errorf("record size = %d, want %d", rs, recordSize)
	}
	if idlen := body[20]; idlen != 65 {
		t.Errorf("key id length = %d, want 65", idlen)
	}
	asPubBytes := body[21:86]
	ciphertext := body[86:]
	asPub, err := ecdh.P256().NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatalf("parse ephemeral key: %v", err)
	}
	shared, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatalf("derive shared secret: %v", err)
	}
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(keyInfo), 32)
	if err != nil {
		t.Fatalf("hkdf ikm: %v", err)
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		t.Fatalf("hkdf cek: %v", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		t.Fatalf("hkdf nonce: %v", err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatalf("missing record delimiter: %v", plain)
	}
	if string(plain[:len(plain)-1]) != string(payload) {
		t.Errorf("decrypted payload = %q, want %q", plain[:len(plain)-1], payload)
	}

	if _, err := encryptPayload(payload, "not-a-key", "not-auth"); err == nil {
		t.Errorf("invalid keys should fail")
	}
}

func TestVAPIDAuthorizationAndKeys(t *testing.T) {
	pub, priv, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("GenerateVAPIDKeys: %v", err)
	}
	pubBytes, err := base64.RawURLEncoding.DecodeString(pub)
	if err != nil || len(pubBytes) != 65 {
		t.Fatalf("public key decode = %d bytes, err=%v", len(pubBytes), err)
	}
	privBytes, err := base64.RawURLEncoding.DecodeString(priv)
	if err != nil || len(privBytes) != 32 {
		t.Fatalf("private key decode = %d bytes, err=%v", len(privBytes), err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	header, err := vapidAuthorization("https://push.example/sub?id=1", "mailto:admin@example.test", priv, pub, now)
	if err != nil {
		t.Fatalf("vapidAuthorization: %v", err)
	}
	if !strings.HasPrefix(header, "vapid t=") || !strings.Contains(header, ", k="+pub) {
		t.Fatalf("unexpected header: %q", header)
	}
	token := strings.TrimPrefix(header, "vapid t=")
	if idx := strings.Index(token, ", k="); idx >= 0 {
		token = token[:idx]
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt parts = %d", len(parts))
	}
	headerJSON, _ := base64.RawURLEncoding.DecodeString(parts[0])
	if !strings.Contains(string(headerJSON), `"alg":"ES256"`) {
		t.Errorf("jwt header = %s", headerJSON)
	}
	claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	if claims.Aud != "https://push.example" || claims.Sub != "mailto:admin@example.test" || claims.Exp != now.Add(12*time.Hour).Unix() {
		t.Errorf("claims = %+v", claims)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		t.Fatalf("signature decode: len=%d err=%v", len(sig), err)
	}
	pubKey := &ecdsa.PublicKey{
		Curve: elliptic.P256(),
		X:     new(big.Int).SetBytes(pubBytes[1:33]),
		Y:     new(big.Int).SetBytes(pubBytes[33:65]),
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pubKey, digest[:], r, s) {
		t.Errorf("VAPID signature did not verify")
	}
}

func TestSendAgainstMockPushService(t *testing.T) {
	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	sub := model.PushSubscription{
		Endpoint: "", // replaced below
		P256DH:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}
	var gotHeader http.Header
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Clone()
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	sub.Endpoint = server.URL + "/push/abc"

	pub, priv, err := GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("keys: %v", err)
	}
	res := Send(context.Background(), server.Client(), sub, []byte(`{"title":"KNOTIA","body":"hi"}`), "mailto:admin@example.test", priv, pub)
	if !res.OK || res.Err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("Send result = %+v", res)
	}
	if gotHeader.Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("Content-Encoding = %q", gotHeader.Get("Content-Encoding"))
	}
	if gotHeader.Get("TTL") == "" {
		t.Errorf("TTL header missing")
	}
	if !strings.HasPrefix(gotHeader.Get("Authorization"), "vapid t=") {
		t.Errorf("Authorization = %q", gotHeader.Get("Authorization"))
	}
	if len(gotBody) <= headerSize {
		t.Errorf("body length = %d", len(gotBody))
	}

	// 410 marks the subscription as gone.
	goneServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
	}))
	defer goneServer.Close()
	goneSub := sub
	goneSub.Endpoint = goneServer.URL + "/push/gone"
	res = Send(context.Background(), goneServer.Client(), goneSub, []byte(`{"title":"KNOTIA"}`), "mailto:admin@example.test", priv, pub)
	if !res.Gone || res.OK || res.Err == nil {
		t.Errorf("410 result = %+v", res)
	}

	// 500 is a failure but not gone.
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errServer.Close()
	errSub := sub
	errSub.Endpoint = errServer.URL + "/push/err"
	res = Send(context.Background(), errServer.Client(), errSub, []byte(`{"title":"KNOTIA"}`), "mailto:admin@example.test", priv, pub)
	if res.OK || res.Gone || res.Err == nil {
		t.Errorf("500 result = %+v", res)
	}
}
