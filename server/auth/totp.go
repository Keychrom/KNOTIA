package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriodSeconds = 30
	totpDigits        = 6
	totpSecretBytes   = 20
)

// GenerateTOTPSecret returns a random 160-bit Base32 TOTP secret (no padding).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, totpSecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate totp secret: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	if clean == "" {
		return nil, fmt.Errorf("auth: empty totp secret")
	}
	if key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean); err == nil {
		return key, nil
	}
	key, err := base32.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("auth: invalid totp secret")
	}
	return key, nil
}

// TOTPStep returns the 30-second TOTP time step for t.
func TOTPStep(t time.Time) int64 {
	return t.UTC().Unix() / totpPeriodSeconds
}

func totpCodeForStep(key []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%0*d", totpDigits, value%1_000_000)
}

// GenerateTOTPCode computes the 6-digit TOTP code for secret at time t.
func GenerateTOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	return totpCodeForStep(key, TOTPStep(t)), nil
}

// VerifyTOTPCode checks code against secret allowing one 30-second step of
// clock skew in either direction. It returns the matched time step.
func VerifyTOTPCode(secret, code string, t time.Time) (int64, bool) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return 0, false
	}
	clean := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code))
	if len(clean) != totpDigits {
		return 0, false
	}
	for _, digit := range clean {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	now := TOTPStep(t)
	for _, delta := range []int64{0, -1, 1} {
		step := now + delta
		expected := totpCodeForStep(key, step)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(clean)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// OTPAuthURL builds an otpauth://totp URI for authenticator apps.
func OTPAuthURL(issuer, accountName, secret string) string {
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	label := url.PathEscape(issuer + ":" + accountName)
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// NormalizeRecoveryCode strips spaces/hyphens and lowercases a recovery code.
func NormalizeRecoveryCode(code string) string {
	clean := strings.NewReplacer("-", "", " ", "", "\t", "").Replace(strings.TrimSpace(code))
	return strings.ToLower(clean)
}

// HashRecoveryCode returns the SHA-256 hex hash of a normalized recovery code.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}

// GenerateRecoveryCodes creates count human-readable recovery codes and their
// SHA-256 hashes. Codes look like "ABCDE-FGHIJ".
func GenerateRecoveryCodes(count int) ([]string, []string, error) {
	if count <= 0 {
		return nil, nil, fmt.Errorf("auth: recovery code count must be positive")
	}
	codes := make([]string, 0, count)
	hashes := make([]string, 0, count)
	for i := 0; i < count; i++ {
		buf := make([]byte, 5)
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, fmt.Errorf("auth: generate recovery code: %w", err)
		}
		raw := strings.ToUpper(hex.EncodeToString(buf))
		code := raw[:5] + "-" + raw[5:]
		codes = append(codes, code)
		hashes = append(hashes, HashRecoveryCode(code))
	}
	return codes, hashes, nil
}
