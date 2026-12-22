// Package apub implements ActivityPub federation for native KNOTIA accounts:
// WebFinger, Actor documents, signed inbox processing and outbound delivery.
package apub

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	// ASContext is the ActivityStreams 2.0 context.
	ASContext = "https://www.w3.org/ns/activitystreams"
	// SecurityContext is the ActivityPub security vocabulary context (publicKey).
	SecurityContext = "https://w3id.org/security/v1"
	// PublicCollection is the ActivityStreams public addressing pseudo-collection.
	PublicCollection = "https://www.w3.org/ns/activitystreams#Public"
	// SignatureAlgorithm is the HTTP Signature algorithm used for this build.
	SignatureAlgorithm = "rsa-sha256"
	// MaxClockSkew is the maximum allowed Date header skew on inbound requests.
	MaxClockSkew = 5 * time.Minute
)

// Signature errors.
var (
	ErrMissingSignature = errors.New("apub: missing signature")
	ErrInvalidSignature = errors.New("apub: invalid signature")
	ErrStaleRequest     = errors.New("apub: request date outside allowed skew")
	ErrDigestMismatch   = errors.New("apub: body digest mismatch")
)

// KeyResolver resolves a signature keyId to an RSA public key in PEM form.
type KeyResolver interface {
	ResolvePublicKey(ctx context.Context, keyID string) (publicKeyPEM string, err error)
}

// GenerateKeyPair creates an RSA-2048 key pair encoded as PEM strings.
func GenerateKeyPair() (privatePEM, publicPEM string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", fmt.Errorf("apub: generate RSA key: %w", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", fmt.Errorf("apub: encode private key: %w", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("apub: encode public key: %w", err)
	}
	privatePEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	publicPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	return privatePEM, publicPEM, nil
}

func parsePrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("apub: invalid private key PEM")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("apub: private key is not RSA")
		}
		return rsaKey, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, fmt.Errorf("apub: parse private key failed")
}

func parsePublicKey(pemStr string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("apub: invalid public key PEM")
	}
	if parsed, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		rsaKey, ok := parsed.(*rsa.PublicKey)
		if !ok {
			return nil, fmt.Errorf("apub: public key is not RSA")
		}
		return rsaKey, nil
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, fmt.Errorf("apub: parse public key failed")
}

// DigestHeader returns the Digest header value for body (SHA-256).
func DigestHeader(body []byte) string {
	sum := sha256.Sum256(body)
	return "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
}

// SignRequest adds Date, Digest and Signature (draft-cavage, rsa-sha256)
// headers to req.
func SignRequest(req *http.Request, body []byte, keyID, privatePEM string, now time.Time) error {
	priv, err := parsePrivateKey(privatePEM)
	if err != nil {
		return err
	}
	req.Header.Set("Date", now.UTC().Format(http.TimeFormat))
	headers := []string{"(request-target)", "host", "date"}
	if len(body) > 0 {
		req.Header.Set("Digest", DigestHeader(body))
		if req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/activity+json")
		}
		headers = append(headers, "digest", "content-type")
	}
	signingString := buildSigningString(req, headers)
	digest := sha256.Sum256([]byte(signingString))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		return fmt.Errorf("apub: sign request: %w", err)
	}
	req.Header.Set("Signature", fmt.Sprintf(`keyId="%s",algorithm="%s",headers="%s",signature="%s"`,
		keyID, SignatureAlgorithm, strings.Join(headers, " "), base64.StdEncoding.EncodeToString(sig)))
	return nil
}

// ParseSignatureHeader parses a Signature header into its parameters.
func ParseSignatureHeader(header string) (map[string]string, error) {
	if strings.TrimSpace(header) == "" {
		return nil, ErrMissingSignature
	}
	out := make(map[string]string)
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			return nil, fmt.Errorf("%w: malformed parameter", ErrInvalidSignature)
		}
		out[strings.TrimSpace(kv[0])] = strings.Trim(strings.TrimSpace(kv[1]), `"`)
	}
	if _, ok := out["signature"]; !ok {
		return nil, fmt.Errorf("%w: missing signature parameter", ErrInvalidSignature)
	}
	return out, nil
}

// VerifyRequest verifies the HTTP Signature, Date and Digest of an ActivityPub
// request.
func VerifyRequest(ctx context.Context, r *http.Request, body []byte, resolver KeyResolver, now time.Time) error {
	params, err := ParseSignatureHeader(r.Header.Get("Signature"))
	if err != nil {
		return err
	}
	keyID := params["keyId"]
	if keyID == "" {
		return fmt.Errorf("%w: missing keyId", ErrMissingSignature)
	}
	if alg := params["algorithm"]; alg != "" && alg != SignatureAlgorithm && alg != "hs2019" {
		return fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidSignature, alg)
	}
	headers := strings.Fields(params["headers"])
	if len(headers) == 0 {
		return fmt.Errorf("%w: missing headers list", ErrInvalidSignature)
	}
	present := make(map[string]bool, len(headers))
	for _, h := range headers {
		present[strings.ToLower(h)] = true
	}
	required := []string{"(request-target)", "host", "date"}
	if len(body) > 0 {
		required = append(required, "digest")
	}
	for _, h := range required {
		if !present[h] {
			return fmt.Errorf("%w: required header %q is not signed", ErrInvalidSignature, h)
		}
	}
	pubPEM, err := resolver.ResolvePublicKey(ctx, keyID)
	if err != nil {
		return fmt.Errorf("apub: resolve key %s: %w", keyID, err)
	}
	pub, err := parsePublicKey(pubPEM)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(params["signature"])
	if err != nil {
		return fmt.Errorf("%w: decode signature: %v", ErrInvalidSignature, err)
	}
	signingString := buildSigningString(r, headers)
	digest := sha256.Sum256([]byte(signingString))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		return ErrInvalidSignature
	}
	date, err := http.ParseTime(r.Header.Get("Date"))
	if err != nil {
		return fmt.Errorf("%w: invalid Date header", ErrInvalidSignature)
	}
	skew := now.Sub(date)
	if skew < 0 {
		skew = -skew
	}
	if skew > MaxClockSkew {
		return ErrStaleRequest
	}
	if len(body) > 0 {
		want := DigestHeader(body)
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Digest")), []byte(want)) != 1 {
			return ErrDigestMismatch
		}
	}
	return nil
}

func buildSigningString(r *http.Request, headers []string) string {
	lines := make([]string, 0, len(headers))
	for _, h := range headers {
		switch h {
		case "(request-target)":
			lines = append(lines, "(request-target): "+strings.ToLower(r.Method)+" "+r.URL.RequestURI())
		case "host":
			host := r.Host
			if host == "" {
				host = r.URL.Host
			}
			lines = append(lines, "host: "+host)
		default:
			lines = append(lines, h+": "+strings.Join(r.Header.Values(h), ", "))
		}
	}
	return strings.Join(lines, "\n")
}
