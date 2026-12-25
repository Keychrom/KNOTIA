package store_test

import (
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestRotateAPITokenAndRecoveryCodeReplacement(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	expiry := now.Add(24 * time.Hour)
	first, meta1 := st.CreateAPITokenWithOptions("user-1", "first", now, []string{"read"}, &expiry)
	_, meta2 := st.CreateAPITokenWithOptions("user-1", "second", now, []string{"write"}, nil)
	_ = meta2

	rotated, meta, err := st.RotateAPIToken("user-1", meta1.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated == "" || rotated == first || meta.ID == meta1.ID || meta.Name != "first" {
		t.Fatalf("rotated meta = %+v", meta)
	}
	if meta.ExpiresAt == nil || !meta.ExpiresAt.Equal(expiry) || len(meta.Scopes) != 1 || meta.Scopes[0] != "read" {
		t.Fatalf("rotated fields = %+v", meta)
	}
	if _, ok := st.FindAPIToken(first); ok {
		t.Fatalf("old token should be invalid after rotation")
	}
	found, ok := st.FindAPIToken(rotated)
	if !ok || found.ID != meta.ID {
		t.Fatalf("rotated token lookup = %+v ok=%v", found, ok)
	}
	list := st.ListAPITokens("user-1")
	if len(list) != 2 || list[0].Name != "first" || list[1].Name != "second" {
		t.Fatalf("token order after rotation = %+v", list)
	}
	if _, _, err := st.RotateAPIToken("user-2", meta.ID, now); err != store.ErrForbidden {
		t.Fatalf("cross-account rotate err = %v", err)
	}
	if _, _, err := st.RotateAPIToken("user-1", "missing", now); err != store.ErrNotFound {
		t.Fatalf("missing rotate err = %v", err)
	}
	past := now.Add(-time.Hour)
	_, expired := st.CreateAPITokenWithOptions("user-1", "expired", now, []string{"read"}, &past)
	if _, _, err := st.RotateAPIToken("user-1", expired.ID, now); err != store.ErrNotFound {
		t.Fatalf("expired rotate err = %v", err)
	}

	// Recovery code replacement requires TOTP to be enabled.
	if st.SetTOTPRecoveryCodes("user-1", []string{"hash-a", "hash-b"}) {
		t.Fatalf("recovery code replacement should fail without TOTP")
	}
	st.EnableTOTP("user-1", "JBSWY3DPEHPK3PXP", []string{"old-hash"})
	if !st.SetTOTPRecoveryCodes("user-1", []string{"hash-a", "hash-b"}) {
		t.Fatalf("recovery code replacement failed")
	}
	if count := st.TOTPRecoveryCodeCount("user-1"); count != 2 {
		t.Fatalf("recovery code count = %d", count)
	}
	if st.ConsumeTOTPRecoveryCode("user-1", "old-hash") {
		t.Fatalf("old recovery hash should be gone")
	}
	if !st.ConsumeTOTPRecoveryCode("user-1", "hash-b") || st.TOTPRecoveryCodeCount("user-1") != 1 {
		t.Fatalf("new recovery hash was not consumable")
	}
}
