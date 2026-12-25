package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPMatchesRFC6238Vectors(t *testing.T) {
	// RFC 6238 Appendix B Test Vectors use the ASCII secret
	// "12345678901234567890" (Base32 GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ).
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	vectors := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, v := range vectors {
		at := time.Unix(v.unix, 0).UTC()
		code, err := GenerateTOTPCode(secret, at)
		if err != nil {
			t.Fatalf("GenerateTOTPCode(%d): %v", v.unix, err)
		}
		if code != v.want {
			t.Fatalf("code at %d = %s, want %s", v.unix, code, v.want)
		}
		step, ok := VerifyTOTPCode(secret, code, at)
		if !ok || step != TOTPStep(at) {
			t.Fatalf("VerifyTOTPCode(%d) = step %d ok %v", v.unix, step, ok)
		}
	}
	if _, ok := VerifyTOTPCode(secret, "000000", time.Unix(59, 0)); ok {
		t.Fatalf("wrong code unexpectedly verified")
	}
	// ±1 step skew is accepted; ±2 is rejected.
	at := time.Unix(1111111109, 0).UTC()
	code0, _ := GenerateTOTPCode(secret, at)
	prev := at.Add(-30 * time.Second)
	next := at.Add(30 * time.Second)
	if _, ok := VerifyTOTPCode(secret, code0, prev); !ok {
		t.Fatalf("code should verify one step in the future")
	}
	if _, ok := VerifyTOTPCode(secret, code0, next); !ok {
		t.Fatalf("code should verify one step in the past")
	}
	if _, ok := VerifyTOTPCode(secret, code0, at.Add(60*time.Second)); ok {
		t.Fatalf("code should not verify two steps away")
	}
}

func TestTOTPSecretAndRecoveryCodes(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	if len(secret) != 32 {
		t.Fatalf("base32 secret length = %d, want 32", len(secret))
	}
	if _, err := GenerateTOTPCode(secret, time.Unix(1700000000, 0)); err != nil {
		t.Fatalf("generated secret is not decodable: %v", err)
	}
	uri := OTPAuthURL("KNOTIA", "alice", secret)
	if !strings.HasPrefix(uri, "otpauth://totp/KNOTIA:alice?") || !strings.Contains(uri, "secret="+secret) || !strings.Contains(uri, "issuer=KNOTIA") {
		t.Fatalf("otpauth URL = %s", uri)
	}

	codes, hashes, err := GenerateRecoveryCodes(8)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if len(codes) != 8 || len(hashes) != 8 {
		t.Fatalf("recovery counts = %d/%d", len(codes), len(hashes))
	}
	seen := map[string]bool{}
	for i, code := range codes {
		if len(code) != 11 || code[5] != '-' {
			t.Fatalf("recovery code format = %q", code)
		}
		if seen[code] {
			t.Fatalf("duplicate recovery code")
		}
		seen[code] = true
		if hashes[i] != HashRecoveryCode(code) {
			t.Fatalf("hash mismatch for %q", code)
		}
		// Normalization ignores case, spaces and hyphens.
		if hashes[i] != HashRecoveryCode(strings.ToLower(strings.ReplaceAll(code, "-", " "))) {
			t.Fatalf("hash is not normalization-insensitive for %q", code)
		}
	}
}
