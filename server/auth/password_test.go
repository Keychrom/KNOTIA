package auth_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/auth"
)

func TestHashAndVerifyPassword(t *testing.T) {
	if err := auth.ValidatePassword("short"); !errors.Is(err, auth.ErrWeakPassword) {
		t.Errorf("short password err = %v, want ErrWeakPassword", err)
	}
	hash, err := auth.HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$") {
		t.Errorf("hash format = %q", hash)
	}
	if !auth.VerifyPassword("correct-horse-battery", hash) {
		t.Errorf("correct password did not verify")
	}
	if auth.VerifyPassword("wrong-password", hash) {
		t.Errorf("wrong password verified")
	}
	if auth.VerifyPassword("correct-horse-battery", "garbage") {
		t.Errorf("malformed hash verified")
	}
	hash2, _ := auth.HashPassword("correct-horse-battery")
	if hash == hash2 {
		t.Errorf("hashes should be salted uniquely")
	}
}

func TestTokens(t *testing.T) {
	tok := auth.NewToken("knotia_")
	if !strings.HasPrefix(tok, "knotia_") || len(tok) < 40 {
		t.Errorf("token = %q", tok)
	}
	if auth.HashToken(tok) == tok {
		t.Errorf("token hash must differ from token")
	}
	if auth.HashToken(tok) != auth.HashToken(tok) {
		t.Errorf("token hash must be stable")
	}
	if auth.NewToken("ks_") == auth.NewToken("ks_") {
		t.Errorf("tokens must be unique")
	}
}
