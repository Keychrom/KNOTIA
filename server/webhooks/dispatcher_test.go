package webhooks_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
	"github.com/knotia-project/knotia/server/webhooks"
)

type captured struct {
	event     string
	delivery  string
	timestamp string
	signature string
	body      []byte
	envelope  webhooks.Envelope
}

func captureServer(t *testing.T, statusFn func() int) (*httptest.Server, *[]captured, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var got []captured
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var env webhooks.Envelope
		_ = json.Unmarshal(body, &env)
		mu.Lock()
		got = append(got, captured{
			event: r.Header.Get("X-Knotia-Event"), delivery: r.Header.Get("X-Knotia-Delivery"),
			timestamp: r.Header.Get("X-Knotia-Timestamp"), signature: r.Header.Get("X-Knotia-Signature"),
			body: body, envelope: env,
		})
		mu.Unlock()
		w.WriteHeader(statusFn())
		_, _ = w.Write([]byte("received"))
	}))
	return ts, &got, &mu
}

func TestDispatcherSignsAndFiltersEvents(t *testing.T) {
	st := store.NewMemory()
	clock := func() time.Time { return time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC) }
	ts, got, mu := captureServer(t, func() int { return http.StatusOK })
	defer ts.Close()

	secret := "super-secret-signing-key"
	w1 := &model.Webhook{ID: "wh_1", Name: "all", URL: ts.URL, Secret: secret, Events: []string{"*"}, Enabled: true}
	w2 := &model.Webhook{ID: "wh_2", Name: "accounts", URL: ts.URL + "/accounts", Secret: secret, Events: []string{model.WebhookEventAccountCreated}, Enabled: true}
	w3 := &model.Webhook{ID: "wh_3", Name: "disabled", URL: ts.URL + "/off", Secret: secret, Events: []string{"*"}, Enabled: false}
	for _, w := range []*model.Webhook{w1, w2, w3} {
		if err := st.CreateWebhook(w); err != nil {
			t.Fatalf("create webhook: %v", err)
		}
	}
	disp := webhooks.NewDispatcher(st, "verify.local", nil, clock)
	disp.Emit(model.WebhookEventPostCreated, map[string]any{"post_id": "p1", "content": "hello"})
	disp.Wait()

	mu.Lock()
	count := len(*got)
	var first captured
	if count > 0 {
		first = (*got)[0]
	}
	mu.Unlock()
	if count != 1 {
		t.Fatalf("received %d deliveries, want 1", count)
	}
	if first.event != model.WebhookEventPostCreated {
		t.Fatalf("event = %q", first.event)
	}
	if first.envelope.Event != model.WebhookEventPostCreated || first.envelope.Instance != "verify.local" {
		t.Fatalf("unexpected envelope: %+v", first.envelope)
	}
	if first.envelope.Data["post_id"] != "p1" {
		t.Fatalf("payload data missing: %+v", first.envelope.Data)
	}
	if first.delivery != first.envelope.ID || first.delivery == "" {
		t.Fatalf("delivery id mismatch: header=%q envelope=%q", first.delivery, first.envelope.ID)
	}
	if first.signature != webhooks.Sign(secret, first.timestamp, first.body) {
		t.Fatalf("signature mismatch: %s", first.signature)
	}
	if first.signature == webhooks.Sign("wrong-secret", first.timestamp, first.body) {
		t.Fatalf("signature unexpectedly matches wrong secret")
	}

	// Only the subscribed webhook receives account.created; disabled is skipped.
	disp.Emit(model.WebhookEventAccountCreated, map[string]any{"username": "alice"})
	disp.Wait()
	mu.Lock()
	events := make([]string, 0, len(*got))
	for _, c := range *got {
		events = append(events, c.event)
	}
	mu.Unlock()
	if len(events) != 3 {
		t.Fatalf("received %d total deliveries, want 3: %v", len(events), events)
	}

	deliveries := st.ListWebhookDeliveries("", "", 0)
	if len(deliveries) != 3 {
		t.Fatalf("stored %d deliveries, want 3", len(deliveries))
	}
	for _, d := range deliveries {
		if d.Status != model.WebhookStatusDelivered || d.ResponseCode != http.StatusOK {
			t.Fatalf("unexpected delivery result: %+v", d)
		}
	}
	wh, _ := st.GetWebhook("wh_1")
	if wh.DeliveryCount != 2 || wh.FailureCount != 0 || wh.LastDeliveryStatus != model.WebhookStatusDelivered {
		t.Fatalf("unexpected webhook counters: %+v", wh)
	}
}

func TestDispatcherFailureTestAndRetry(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	var fail atomic.Bool
	fail.Store(true)
	ts, got, mu := captureServer(t, func() int {
		if fail.Load() {
			return http.StatusInternalServerError
		}
		return http.StatusOK
	})
	defer ts.Close()

	w := &model.Webhook{ID: "wh_f", Name: "flaky", URL: ts.URL, Secret: "secret-key-123", Events: []string{"*"}, Enabled: false}
	if err := st.CreateWebhook(w); err != nil {
		t.Fatalf("create: %v", err)
	}
	disp := webhooks.NewDispatcher(st, "verify.local", nil, clock)

	// Test sends webhook.test even when the webhook is disabled.
	del := disp.Test(*w)
	if del.Status != model.WebhookStatusFailed || del.ResponseCode != http.StatusInternalServerError {
		t.Fatalf("test delivery = %+v", del)
	}
	if del.Event != model.WebhookEventTest {
		t.Fatalf("test event = %q", del.Event)
	}
	if del.Error == "" {
		t.Fatalf("failed delivery missing error")
	}
	wh, _ := st.GetWebhook("wh_f")
	if wh.DeliveryCount != 0 || wh.FailureCount != 0 || wh.LastDeliveryAt != nil {
		t.Fatalf("test events must not update webhook delivery counters: %+v", wh)
	}

	// Retry succeeds after the endpoint recovers and links retry_of to the original.
	fail.Store(false)
	retried, err := disp.Retry(del.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retried.Status != model.WebhookStatusDelivered || retried.ResponseCode != http.StatusOK {
		t.Fatalf("retry delivery = %+v", retried)
	}
	if retried.RetryOf != del.ID || retried.ID == del.ID {
		t.Fatalf("retry linkage wrong: new=%q old=%q retry_of=%q", retried.ID, del.ID, retried.RetryOf)
	}
	if retried.Payload == "" {
		t.Fatalf("retry payload missing")
	}
	mu.Lock()
	last := (*got)[len(*got)-1]
	mu.Unlock()
	if last.envelope.Event != model.WebhookEventTest || last.envelope.ID != retried.ID {
		t.Fatalf("retried envelope = %+v", last.envelope)
	}
	if last.signature != webhooks.Sign(w.Secret, last.timestamp, last.body) {
		t.Fatalf("retried signature mismatch")
	}

	// Unknown delivery returns an error.
	if _, err := disp.Retry("missing"); err == nil {
		t.Fatalf("retry of missing delivery should fail")
	}
}
