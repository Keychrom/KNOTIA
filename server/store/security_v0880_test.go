package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/store"
)

func TestAPITokenUpdateStore(t *testing.T) {
	st := store.NewMemory()
	now := time.Now().UTC().Truncate(time.Second)
	expiry := now.Add(24 * time.Hour)
	plain, meta := st.CreateAPITokenWithPolicy("user-1", "cli", now, []string{"read"}, &expiry, []string{"203.0.113.0/24"})
	if found, ok := st.FindAPIToken(plain); !ok || found == nil {
		t.Fatalf("token missing after create")
	}

	newExpiry := now.Add(72 * time.Hour)
	updated, err := st.UpdateAPIToken("user-1", meta.ID, "renamed", []string{"read", "write"}, []string{"198.51.100.0/24"}, &newExpiry)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.ID != meta.ID || updated.Prefix != meta.Prefix || updated.Name != "renamed" || !updated.CreatedAt.Equal(meta.CreatedAt) {
		t.Fatalf("identity fields changed: %+v", updated)
	}
	if len(updated.Scopes) != 2 || updated.Scopes[1] != "write" {
		t.Fatalf("updated scopes = %v", updated.Scopes)
	}
	if len(updated.AllowedIPs) != 1 || updated.AllowedIPs[0] != "198.51.100.0/24" {
		t.Fatalf("updated allowed_ips = %v", updated.AllowedIPs)
	}
	if updated.ExpiresAt == nil || !updated.ExpiresAt.Equal(newExpiry) {
		t.Fatalf("updated expiry = %v", updated.ExpiresAt)
	}
	got, err := st.GetAPIToken("user-1", meta.ID)
	if err != nil || got.Name != "renamed" || len(got.Scopes) != 2 {
		t.Fatalf("get updated token = %+v err=%v", got, err)
	}
	if _, err := st.GetAPIToken("user-2", meta.ID); err != store.ErrForbidden {
		t.Fatalf("cross-account get err = %v", err)
	}
	if _, err := st.UpdateAPIToken("user-2", meta.ID, "x", nil, nil, nil); err != store.ErrForbidden {
		t.Fatalf("cross-account update err = %v", err)
	}
	if _, err := st.UpdateAPIToken("user-1", "missing", "x", nil, nil, nil); err != store.ErrNotFound {
		t.Fatalf("missing update err = %v", err)
	}

	// Clearing expiry and legacy empty scopes.
	cleared, err := st.UpdateAPIToken("user-1", meta.ID, "renamed", nil, nil, nil)
	if err != nil || cleared.ExpiresAt != nil || len(cleared.Scopes) != 0 || len(cleared.AllowedIPs) != 0 {
		t.Fatalf("cleared update = %+v err=%v", cleared, err)
	}

	// Persistence round-trip keeps updated metadata.
	_, persisted := st.CreateAPITokenWithPolicy("user-1", "persist", now, []string{"read"}, &newExpiry, []string{"198.51.100.7/32"})
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	loadedToken, err := loaded.GetAPIToken("user-1", persisted.ID)
	if err != nil || len(loadedToken.AllowedIPs) != 1 || loadedToken.AllowedIPs[0] != "198.51.100.7/32" {
		t.Fatalf("loaded token = %+v err=%v", loadedToken, err)
	}

	// Expired tokens cannot be updated and are pruned.
	past := now.Add(-time.Hour)
	_, expired := st.CreateAPITokenWithOptions("user-1", "expired", now, []string{"read"}, &past)
	if _, err := st.UpdateAPIToken("user-1", expired.ID, "x", []string{"read"}, nil, nil); err != store.ErrNotFound {
		t.Fatalf("expired update err = %v", err)
	}
	if _, err := st.GetAPIToken("user-1", expired.ID); err != store.ErrNotFound {
		t.Fatalf("expired token was not pruned: %v", err)
	}
}
