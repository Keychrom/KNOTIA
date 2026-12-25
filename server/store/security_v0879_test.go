package store_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestKnownClientsAndSessionTrustPersistence(t *testing.T) {
	st := store.NewMemory()
	now := time.Now().UTC().Truncate(time.Second)

	c1, isNew := st.RecordLoginClient("user-1", "203.0.113.5", "UA-1", now)
	if !isNew || c1.LoginCount != 1 || c1.Trusted {
		t.Fatalf("first known client = %+v new=%v", c1, isNew)
	}
	c2, isNew := st.RecordLoginClient("user-1", "203.0.113.5", "UA-1", now.Add(time.Minute))
	if isNew || c2.LoginCount != 2 || !c2.LastSeenAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("second known client = %+v new=%v", c2, isNew)
	}

	_, sess1 := st.CreateSessionWithMeta("user-1", now, time.Hour, model.SessionMeta{
		UserAgent: "UA-1", IP: "203.0.113.5", NewDevice: true,
	})
	_, sess2 := st.CreateSessionWithMeta("user-1", now.Add(time.Minute), time.Hour, model.SessionMeta{
		UserAgent: "UA-1", IP: "203.0.113.5",
	})
	if !sess1.NewDevice || sess1.Trusted {
		t.Fatalf("sess1 flags = %+v", sess1)
	}
	trusted, err := st.SetSessionTrusted("user-1", sess1.ID, true)
	if err != nil || !trusted.Trusted {
		t.Fatalf("trust sess1: %+v err=%v", trusted, err)
	}
	for _, s := range st.ListSessions("user-1") {
		if !s.Trusted {
			t.Fatalf("session not trusted after SetSessionTrusted: %+v", s)
		}
	}
	clients := st.ListKnownClients("user-1")
	if len(clients) != 1 || !clients[0].Trusted {
		t.Fatalf("known clients after trust = %+v", clients)
	}
	// Future logins from the trusted device inherit Trusted.
	client, isNew := st.RecordLoginClient("user-1", "203.0.113.5", "UA-1", now.Add(2*time.Minute))
	if isNew || !client.Trusted {
		t.Fatalf("trusted login client = %+v new=%v", client, isNew)
	}
	_, sess3 := st.CreateSessionWithMeta("user-1", now.Add(2*time.Minute), time.Hour, model.SessionMeta{
		UserAgent: "UA-1", IP: "203.0.113.5", Trusted: client.Trusted,
	})
	if !sess3.Trusted || sess3.NewDevice {
		t.Fatalf("inherited sess3 flags = %+v", sess3)
	}

	// Untrust applies to matching sessions and known client.
	if untrusted, err := st.SetSessionTrusted("user-1", sess2.ID, false); err != nil || untrusted.Trusted {
		t.Fatalf("untrust sess2: %+v err=%v", untrusted, err)
	}
	for _, s := range st.ListSessions("user-1") {
		if s.Trusted {
			t.Fatalf("session still trusted after untrust: %+v", s)
		}
	}
	if clients := st.ListKnownClients("user-1"); len(clients) != 1 || clients[0].Trusted {
		t.Fatalf("known client still trusted: %+v", clients)
	}
	if _, err := st.SetSessionTrusted("user-2", sess1.ID, true); err != store.ErrForbidden {
		t.Fatalf("cross-account trust err = %v", err)
	}
	if _, err := st.SetSessionTrusted("user-1", "missing", true); err != store.ErrNotFound {
		t.Fatalf("missing trust err = %v", err)
	}

	// Known client history is capped per account, evicting the oldest entry.
	for i := 0; i < 55; i++ {
		st.RecordLoginClient("user-3", fmt.Sprintf("198.51.100.%d", i+1), "UA", now.Add(time.Duration(i)*time.Second))
	}
	capped := st.ListKnownClients("user-3")
	if len(capped) != 50 {
		t.Fatalf("known clients cap = %d, want 50", len(capped))
	}
	if capped[0].IP != "198.51.100.55" {
		t.Fatalf("newest known client = %+v", capped[0])
	}

	// Trust and new-device flags plus known client history persist.
	if _, err := st.SetSessionTrusted("user-1", sess1.ID, true); err != nil {
		t.Fatalf("re-trust: %v", err)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	loadedClients := loaded.ListKnownClients("user-1")
	if len(loadedClients) != 1 || !loadedClients[0].Trusted || loadedClients[0].IP != "203.0.113.5" {
		t.Fatalf("loaded known clients = %+v", loadedClients)
	}
	loadedSessions := loaded.ListSessions("user-1")
	if len(loadedSessions) != 3 {
		t.Fatalf("loaded sessions = %d, want 3", len(loadedSessions))
	}
	for _, s := range loadedSessions {
		if !s.Trusted {
			t.Fatalf("loaded session trust lost: %+v", s)
		}
	}
}
