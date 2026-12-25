package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestCustomEmojiStoreAndSnapshotRoundTrip(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)
	e1 := &model.CustomEmoji{Shortcode: "BlobCat", URL: "https://cdn.example/blobcat.png", Category: "cats", Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateCustomEmoji(e1); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.CreateCustomEmoji(e1); err != store.ErrConflict {
		t.Fatalf("duplicate create err = %v", err)
	}
	got, err := st.GetCustomEmoji("BLOBCAT")
	if err != nil || got.Shortcode != "blobcat" || got.URL != e1.URL {
		t.Fatalf("get by normalized shortcode = %+v err=%v", got, err)
	}
	e2 := &model.CustomEmoji{Shortcode: "hidden", URL: "/media/m1", Enabled: false, CreatedAt: now, UpdatedAt: now}
	if err := st.CreateCustomEmoji(e2); err != nil {
		t.Fatalf("create disabled: %v", err)
	}
	if got := st.ListCustomEmojis(false); len(got) != 1 || got[0].Shortcode != "blobcat" {
		t.Fatalf("enabled list = %+v", got)
	}
	if got := st.ListCustomEmojis(true); len(got) != 2 {
		t.Fatalf("all list len = %d", len(got))
	}
	got.Category = "updated"
	got.UpdatedAt = now.Add(time.Hour)
	if err := st.UpdateCustomEmoji(got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if again, _ := st.GetCustomEmoji("blobcat"); again.Category != "updated" {
		t.Fatalf("update not applied: %+v", again)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	list := loaded.ListCustomEmojis(true)
	if len(list) != 2 || list[0].Shortcode != "blobcat" || list[0].Category != "updated" || list[1].Enabled {
		t.Fatalf("loaded emojis = %+v", list)
	}
	if err := loaded.DeleteCustomEmoji("blobcat"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := loaded.GetCustomEmoji("blobcat"); err != store.ErrNotFound {
		t.Fatalf("get after delete err = %v", err)
	}
	if err := loaded.DeleteCustomEmoji("missing"); err != store.ErrNotFound {
		t.Fatalf("delete missing err = %v", err)
	}
	missing := &model.CustomEmoji{Shortcode: "missing", URL: "https://example.test/x.png"}
	if err := loaded.UpdateCustomEmoji(missing); err != store.ErrNotFound {
		t.Fatalf("update missing err = %v", err)
	}
}
