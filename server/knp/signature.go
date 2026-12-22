package knp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	// SignatureAlgorithm is the only algorithm accepted by KNP v0.1.
	SignatureAlgorithm = "ed25519"
	// MaxClockSkew is the maximum allowed difference between the Date header
	// and the verifier's clock.
	MaxClockSkew = 5 * time.Minute
)

// Signature-related errors.
var (
	ErrMissingSignature = errors.New("knp: missing signature")
	ErrInvalidSignature = errors.New("knp: invalid signature")
	ErrStaleRequest     = errors.New("knp: request date outside allowed skew")
	ErrDigestMismatch   = errors.New("knp: body digest mismatch")
)

// KeyResolver resolves a keyId to a base64 Ed25519 public key.
type KeyResolver interface {
	ResolveKey(ctx context.Context, keyID string) (publicKeyB64 string, err error)
}

// KeySetResolver is an optional extension of KeyResolver that returns the
// active public key plus any previous keys still valid during a rotation grace
// period. Resolvers implementing it allow verification with retired keys.
type KeySetResolver interface {
	ResolveKeys(ctx context.Context, keyID string) ([]string, error)
}

func resolvePublicKeys(ctx context.Context, resolver KeyResolver, keyID string) ([]string, error) {
	if set, ok := resolver.(KeySetResolver); ok {
		keys, err := set.ResolveKeys(ctx, keyID)
		if err != nil {
			return nil, err
		}
		if len(keys) > 0 {
			return keys, nil
		}
	}
	key, err := resolver.ResolveKey(ctx, keyID)
	if err != nil {
		return nil, err
	}
	return []string{key}, nil
}

// VerifyBase64Any verifies a base64 signature against any of the candidate
// base64 public keys.
func VerifyBase64Any(publicKeys []string, msg []byte, sigB64 string) error {
	if len(publicKeys) == 0 {
		return ErrInvalidSignature
	}
	var lastErr error = ErrInvalidSignature
	for _, pub := range publicKeys {
		err := VerifyBase64(pub, msg, sigB64)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

// DigestHeader returns the Digest header value for body (SHA-256).
func DigestHeader(body []byte) string {
	sum := sha256.Sum256(body)
	return "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
}

// SignRequest adds Date, Digest (for requests with a body) and Signature
// headers to req following specifications/federation/authentication.md.
func SignRequest(req *http.Request, body []byte, key *Key, now time.Time) error {
	if key == nil || !key.Ready() {
		return fmt.Errorf("knp: signing key is not ready")
	}
	req.Header.Set("Date", now.UTC().Format(http.TimeFormat))
	headers := []string{"(request-target)", "host", "date"}
	if len(body) > 0 {
		req.Header.Set("Digest", DigestHeader(body))
		if req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}
		headers = append(headers, "digest", "content-type")
	}
	signingString := buildSigningString(req, headers)
	req.Header.Set("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="%s",headers="%s",signature="%s"`,
		key.KeyID, SignatureAlgorithm, strings.Join(headers, " "), key.SignBase64([]byte(signingString)),
	))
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
			return nil, fmt.Errorf("%w: malformed parameter %q", ErrInvalidSignature, part)
		}
		key := strings.TrimSpace(kv[0])
		val := strings.Trim(strings.TrimSpace(kv[1]), `"`)
		out[key] = val
	}
	if _, ok := out["signature"]; !ok {
		return nil, fmt.Errorf("%w: missing signature parameter", ErrInvalidSignature)
	}
	return out, nil
}

// VerifyRequest verifies the HTTP Signature, Date and Digest of an incoming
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
	if alg := params["algorithm"]; alg != "" && alg != SignatureAlgorithm {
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
		required = append(required, "digest", "content-type")
	}
	for _, h := range required {
		if !present[h] {
			return fmt.Errorf("%w: required header %q is not signed", ErrInvalidSignature, h)
		}
	}

	pubKeys, err := resolvePublicKeys(ctx, resolver, keyID)
	if err != nil {
		return fmt.Errorf("knp: resolve key %s: %w", keyID, err)
	}
	signingString := buildSigningString(r, headers)
	if err := VerifyBase64Any(pubKeys, []byte(signingString), params["signature"]); err != nil {
		return err
	}

	dateRaw := r.Header.Get("Date")
	date, err := http.ParseTime(dateRaw)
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
		got := r.Header.Get("Digest")
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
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
			lines = append(lines, "host: "+requestHost(r))
		default:
			lines = append(lines, h+": "+strings.Join(r.Header.Values(h), ", "))
		}
	}
	return strings.Join(lines, "\n")
}

func requestHost(r *http.Request) string {
	if r.Host != "" {
		return r.Host
	}
	return r.URL.Host
}
