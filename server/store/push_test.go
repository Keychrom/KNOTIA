package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

func TestPushPersistenceAndNotificationHook(t *testing.T) {
	st := NewMemory()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	sub, err := st.UpsertPushSubscription(&model.PushSubscription{
		AccountID: "acc-1", Endpoint: "https://push.example/sub/1",
		P256DH: "p256dh-key", Auth: "auth-secret", UserAgent: "TestBrowser/1.0", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("UpsertPushSubscription: %v", err)
	}
	if sub.ID == "" {
		t.Fatalf("subscription id missing")
	}
	// Same account+endpoint updates in place.
	updated, err := st.UpsertPushSubscription(&model.PushSubscription{
		AccountID: "acc-1", Endpoint: "https://push.example/sub/1",
		P256DH: "p256dh-key-2", Auth: "auth-secret-2", CreatedAt: now.Add(time.Minute),
	})
	if err != nil || updated.ID != sub.ID || updated.P256DH != "p256dh-key-2" {
		t.Fatalf("upsert existing = %+v err=%v", updated, err)
	}
	if got := st.ListPushSubscriptions("acc-1"); len(got) != 1 {
		t.Fatalf("subscriptions = %d, want 1", len(got))
	}
	st.RecordPushResult(sub.ID, now.Add(2*time.Minute), true)
	st.RecordPushResult(sub.ID, now.Add(3*time.Minute), false)
	prefs := st.SetPushPreferences("acc-1", map[string]bool{model.NotificationLike: false}, now)
	if prefs.Types[model.NotificationLike] {
		t.Errorf("stored like preference = true, want false")
	}
	st.SetWebPushKeys("public-key", "private-key")

	// The notification hook is invoked outside the store lock.
	var hooked []model.Notification
	st.SetNotificationHook(func(n model.Notification) {
		hooked = append(hooked, n)
		// Reading the store from the hook must not deadlock.
		_ = st.ListPushSubscriptions(n.AccountID)
	})
	st.AddNotification(&model.Notification{ID: "notif-1", AccountID: "acc-1", Type: model.NotificationLike, CreatedAt: now})
	if len(hooked) != 1 || hooked[0].ID != "notif-1" {
		t.Fatalf("hook calls = %+v", hooked)
	}

	// Snapshot round-trip preserves subscriptions, preferences and keys.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	loaded := NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	subs := loaded.ListPushSubscriptions("acc-1")
	if len(subs) != 1 || subs[0].P256DH != "p256dh-key-2" || subs[0].FailureCount != 1 || subs[0].LastUsedAt == nil {
		t.Errorf("loaded subscriptions = %+v", subs)
	}
	loadedPrefs := loaded.GetPushPreferences("acc-1")
	if enabled, ok := loadedPrefs.Types[model.NotificationLike]; !ok || enabled {
		t.Errorf("loaded preferences = %+v", loadedPrefs)
	}
	pub, priv := loaded.GetWebPushKeys()
	if pub != "public-key" || priv != "private-key" {
		t.Errorf("loaded keys = %q / %q", pub, priv)
	}
}
