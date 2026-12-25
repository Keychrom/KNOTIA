package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestTOTPStoreAndSnapshotRoundTrip(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if st.TOTPEnabled("user-1") {
		t.Fatalf("new account should not have TOTP enabled")
	}
	st.SetTOTPPending("user-1", "PENDING", now.Add(time.Minute))
	if p, ok := st.GetTOTPPending("user-1"); !ok || p.Secret != "PENDING" {
		t.Fatalf("pending = %+v ok=%v", p, ok)
	}
	hashes := []string{"hash-a", "hash-b", "hash-c"}
	st.EnableTOTP("user-1", "SECRET", hashes)
	if _, ok := st.GetTOTPPending("user-1"); ok {
		t.Fatalf("pending setup should be cleared on enable")
	}
	if !st.TOTPEnabled("user-1") || st.TOTPRecoveryCodeCount("user-1") != 3 {
		t.Fatalf("enable state wrong")
	}
	if st.ConsumeTOTPRecoveryCode("user-1", "hash-b") != true {
		t.Fatalf("valid recovery hash should consume")
	}
	if st.ConsumeTOTPRecoveryCode("user-1", "hash-b") != false {
		t.Fatalf("consumed recovery hash must not match again")
	}
	if st.TOTPRecoveryCodeCount("user-1") != 2 {
		t.Fatalf("remaining recovery codes = %d", st.TOTPRecoveryCodeCount("user-1"))
	}
	if !st.ConsumeTOTPStep("user-1", 100) || st.ConsumeTOTPStep("user-1", 100) || st.ConsumeTOTPStep("user-1", 99) {
		t.Fatalf("step replay protection failed")
	}
	if !st.ConsumeTOTPStep("user-1", 101) {
		t.Fatalf("newer step should be accepted")
	}

	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	if !loaded.TOTPEnabled("user-1") || loaded.TOTPRecoveryCodeCount("user-1") != 2 {
		t.Fatalf("loaded TOTP state wrong")
	}
	if secret, ok := loaded.GetTOTPSecret("user-1"); !ok || secret != "SECRET" {
		t.Fatalf("loaded secret = %q ok=%v", secret, ok)
	}
	if loaded.ConsumeTOTPRecoveryCode("user-1", "hash-a") != true {
		t.Fatalf("loaded recovery hash should match")
	}
	loaded.DisableTOTP("user-1")
	if loaded.TOTPEnabled("user-1") || loaded.TOTPRecoveryCodeCount("user-1") != 0 {
		t.Fatalf("disable did not clear state")
	}
	if _, ok := loaded.GetTOTPPending("user-1"); ok {
		t.Fatalf("disable should clear pending")
	}
}
