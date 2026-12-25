package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestAPITokenIPAllowlistPersistence(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	plain, meta := st.CreateAPITokenWithPolicy("user-1", "restricted", now, []string{"read"}, nil, []string{"203.0.113.0/24", "198.51.100.7/32"})
	if len(meta.AllowedIPs) != 2 || meta.AllowedIPs[0] != "203.0.113.0/24" {
		t.Fatalf("meta allowed_ips = %v", meta.AllowedIPs)
	}
	found, ok := st.FindAPIToken(plain)
	if !ok || len(found.AllowedIPs) != 2 {
		t.Fatalf("find allowed_ips = %+v ok=%v", found, ok)
	}
	// Mutating returned copies must not change stored allowlists.
	found.AllowedIPs[0] = "0.0.0.0/0"
	again, _ := st.FindAPIToken(plain)
	if again.AllowedIPs[0] != "203.0.113.0/24" {
		t.Fatalf("stored allowed_ips mutated: %v", again.AllowedIPs)
	}

	rotated, rotatedMeta, err := st.RotateAPIToken("user-1", meta.ID, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if len(rotatedMeta.AllowedIPs) != 2 || rotatedMeta.AllowedIPs[1] != "198.51.100.7/32" {
		t.Fatalf("rotated allowed_ips = %v", rotatedMeta.AllowedIPs)
	}
	if _, ok := st.FindAPIToken(plain); ok {
		t.Fatalf("old token should be invalid after rotation")
	}

	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	loadedToken, ok := loaded.FindAPIToken(rotated)
	if !ok || len(loadedToken.AllowedIPs) != 2 || loadedToken.AllowedIPs[0] != "203.0.113.0/24" {
		t.Fatalf("loaded allowed_ips = %+v ok=%v", loadedToken, ok)
	}
}
