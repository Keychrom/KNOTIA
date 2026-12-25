package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestWebhookStoreAndSnapshotRoundTrip(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	w := &model.Webhook{
		ID: "wh_1", Name: "My Hook", URL: "https://example.test/hook",
		Secret: "secret-key-123", Events: []string{model.WebhookEventPostCreated},
		Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateWebhook(w); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.CreateWebhook(w); err != store.ErrConflict {
		t.Fatalf("duplicate create err = %v", err)
	}
	updated := *w
	updated.Name = "Renamed"
	if err := st.UpdateWebhook(&updated); err != nil {
		t.Fatalf("update: %v", err)
	}
	// Add more than the cap and verify trimming.
	for i := 0; i < store.MaxWebhookDeliveries+10; i++ {
		if err := st.AddWebhookDelivery(model.WebhookDelivery{
			ID: "d", WebhookID: w.ID, Event: model.WebhookEventPostCreated,
			Status: model.WebhookStatusDelivered, Attempts: 1, CreatedAt: now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("add delivery: %v", err)
		}
	}
	if got := len(st.ListWebhookDeliveries("", "", 0)); got != store.MaxWebhookDeliveries {
		t.Fatalf("delivery log len = %d, want %d", got, store.MaxWebhookDeliveries)
	}
	total, failed := st.CountWebhookDeliveries()
	if total != store.MaxWebhookDeliveries || failed != 0 {
		t.Fatalf("counts total=%d failed=%d", total, failed)
	}
	if err := st.AddWebhookDelivery(model.WebhookDelivery{
		ID: "d_fail", WebhookID: w.ID, Event: model.WebhookEventPostCreated,
		Status: model.WebhookStatusFailed, Attempts: 1, CreatedAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("add failed: %v", err)
	}
	if _, failed := st.CountWebhookDeliveries(); failed != 1 {
		t.Fatalf("failed count = %d, want 1", failed)
	}
	if list := st.ListWebhookDeliveries(w.ID, model.WebhookStatusFailed, 10); len(list) != 1 || list[0].ID != "d_fail" {
		t.Fatalf("filtered deliveries = %+v", list)
	}

	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	hooks := loaded.ListWebhooks()
	if len(hooks) != 1 || hooks[0].Name != "Renamed" || len(hooks[0].Events) != 1 || hooks[0].Events[0] != model.WebhookEventPostCreated {
		t.Fatalf("loaded webhooks = %+v", hooks)
	}
	if hooks[0].Secret != w.Secret {
		t.Fatalf("secret not persisted")
	}
	if got := len(loaded.ListWebhookDeliveries("", "", 0)); got != store.MaxWebhookDeliveries {
		t.Fatalf("loaded delivery count = %d", got)
	}
	if err := loaded.DeleteWebhook("wh_1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := loaded.GetWebhook("wh_1"); err != store.ErrNotFound {
		t.Fatalf("get after delete err = %v", err)
	}
}
