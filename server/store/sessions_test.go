package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestSessionStoreManagementAndPersistence(t *testing.T) {
	st := store.NewMemory()
	now := time.Now().UTC()
	token1, sess1 := st.CreateSessionWithMeta("user-1", now, time.Hour, model.SessionMeta{UserAgent: "UA-1", IP: "192.0.2.1"})
	token2, sess2 := st.CreateSessionWithMeta("user-1", now.Add(time.Minute), time.Hour, model.SessionMeta{UserAgent: "UA-2", IP: "192.0.2.2"})
	_, _ = st.CreateSession("user-1", now, time.Hour)
	_, _ = st.CreateSession("user-2", now, time.Hour)
	if sess1.UserAgent != "UA-1" || sess1.IP != "192.0.2.1" || sess1.ID == "" {
		t.Fatalf("session meta = %+v", sess1)
	}
	if _, err := st.GetSession(token1); err != nil {
		t.Fatalf("get session: %v", err)
	}
	list := st.ListSessions("user-1")
	if len(list) != 3 {
		t.Fatalf("list sessions = %d, want 3", len(list))
	}
	if list[0].CreatedAt.Before(list[len(list)-1].CreatedAt) {
		t.Fatalf("sessions should be newest first")
	}

	if err := st.RevokeSessionByID("user-2", sess1.ID); err != store.ErrForbidden {
		t.Fatalf("cross-account revoke err = %v", err)
	}
	if err := st.RevokeSessionByID("user-1", "missing"); err != store.ErrNotFound {
		t.Fatalf("missing revoke err = %v", err)
	}
	if err := st.RevokeSessionByID("user-1", sess1.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := st.GetSession(token1); err != store.ErrNotFound {
		t.Fatalf("revoked session still valid: %v", err)
	}
	if removed := st.RevokeOtherSessions("user-1", sess2.ID); removed != 1 {
		t.Fatalf("revoke others = %d, want 1", removed)
	}
	if got := len(st.ListSessions("user-1")); got != 1 {
		t.Fatalf("sessions after revoke others = %d", got)
	}
	if _, err := st.GetSession(token2); err != nil {
		t.Fatalf("kept session invalid: %v", err)
	}

	// Token expiry, scope persistence and cloning.
	expiredAt := time.Now().UTC().Add(-time.Minute)
	future := time.Now().UTC().Add(time.Hour)
	expiredPlain, expiredMeta := st.CreateAPITokenWithOptions("user-1", "expired", now, []string{"read"}, &expiredAt)
	if expiredMeta == nil || expiredMeta.ExpiresAt == nil {
		t.Fatalf("expired token metadata missing")
	}
	if _, ok := st.FindAPIToken(expiredPlain); ok {
		t.Fatalf("expired token should not authenticate")
	}
	plain, meta := st.CreateAPITokenWithOptions("user-1", "scoped", now, []string{"read", "write"}, &future)
	if meta.Scopes[0] != "read" || meta.ExpiresAt == nil {
		t.Fatalf("token meta = %+v", meta)
	}
	found, ok := st.FindAPIToken(plain)
	if !ok || len(found.Scopes) != 2 || found.LastUsedAt == nil {
		t.Fatalf("find scoped token = %+v ok=%v", found, ok)
	}
	// Mutating the returned copy must not affect stored token scopes.
	found.Scopes[0] = "admin"
	again, _ := st.FindAPIToken(plain)
	if again.Scopes[0] != "read" {
		t.Fatalf("stored token scopes mutated: %+v", again.Scopes)
	}

	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	loadedSessions := loaded.ListSessions("user-1")
	if len(loadedSessions) != 1 || loadedSessions[0].UserAgent != "UA-2" {
		t.Fatalf("loaded sessions = %+v", loadedSessions)
	}
	loadedToken, ok := loaded.FindAPIToken(plain)
	if !ok || len(loadedToken.Scopes) != 2 || loadedToken.ExpiresAt == nil || loadedToken.Scopes[1] != "write" {
		t.Fatalf("loaded token = %+v ok=%v", loadedToken, ok)
	}
}
