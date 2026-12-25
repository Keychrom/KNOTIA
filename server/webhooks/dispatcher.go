// Package webhooks delivers admin-configured outbound webhook events with
// HMAC-SHA256 signatures and records delivery results in the store.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/release"
)

// DefaultTimeout is the per-delivery HTTP timeout.
const DefaultTimeout = 8 * time.Second

const maxErrorRunes = 300

// Store is the subset of store.Memory used by the dispatcher.
type Store interface {
	ListWebhooks() []model.Webhook
	GetWebhook(id string) (*model.Webhook, error)
	GetWebhookDelivery(id string) (*model.WebhookDelivery, error)
	AddWebhookDelivery(d model.WebhookDelivery) error
}

// Envelope is the JSON body sent to webhook endpoints.
type Envelope struct {
	ID        string         `json:"id"`
	Event     string         `json:"event"`
	CreatedAt time.Time      `json:"created_at"`
	Instance  string         `json:"instance"`
	Data      map[string]any `json:"data"`
}

// Dispatcher fans out instance events to subscribed webhooks.
type Dispatcher struct {
	st     Store
	domain string
	logger *slog.Logger
	clock  func() time.Time
	client *http.Client
	wg     sync.WaitGroup
}

// NewDispatcher creates a dispatcher backed by st. domain and clock may be
// empty/nil in tests.
func NewDispatcher(st Store, domain string, logger *slog.Logger, clock func() time.Time) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	if clock == nil {
		clock = time.Now
	}
	return &Dispatcher{
		st:     st,
		domain: domain,
		logger: logger,
		clock:  clock,
		client: &http.Client{Timeout: DefaultTimeout},
	}
}

// SetHTTPClient overrides the HTTP client (primarily for tests).
func (d *Dispatcher) SetHTTPClient(c *http.Client) {
	if c != nil {
		d.client = c
	}
}

// Sign returns the X-Knotia-Signature value for timestamp + "." + body.
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func truncateText(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

// Emit asynchronously delivers event to every enabled, subscribed webhook.
func (d *Dispatcher) Emit(event string, data map[string]any) {
	if d == nil || d.st == nil {
		return
	}
	for _, w := range d.st.ListWebhooks() {
		if !w.SubscribedTo(event) {
			continue
		}
		wh := w
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.deliver(wh, event, data, "")
		}()
	}
}

// Wait blocks until all in-flight asynchronous deliveries finish.
func (d *Dispatcher) Wait() {
	if d != nil {
		d.wg.Wait()
	}
}

// Test synchronously sends a webhook.test event to the given webhook
// regardless of its enabled state or subscriptions.
func (d *Dispatcher) Test(w model.Webhook) model.WebhookDelivery {
	data := map[string]any{
		"webhook_id":   w.ID,
		"webhook_name": w.Name,
		"message":      "This is a test event from KNOTIA.",
	}
	return d.deliver(w, model.WebhookEventTest, data, "")
}

// Retry resends a stored delivery to the current webhook definition (URL and
// secret) and records a new delivery entry linked via retry_of.
func (d *Dispatcher) Retry(deliveryID string) (model.WebhookDelivery, error) {
	if d == nil || d.st == nil {
		return model.WebhookDelivery{}, errors.New("webhooks are not configured")
	}
	old, err := d.st.GetWebhookDelivery(deliveryID)
	if err != nil {
		return model.WebhookDelivery{}, err
	}
	w, err := d.st.GetWebhook(old.WebhookID)
	if err != nil {
		return model.WebhookDelivery{}, fmt.Errorf("webhook for delivery %s no longer exists", deliveryID)
	}
	if old.Payload == "" {
		return model.WebhookDelivery{}, errors.New("stored delivery has no payload")
	}
	var env Envelope
	if err := json.Unmarshal([]byte(old.Payload), &env); err != nil {
		return model.WebhookDelivery{}, fmt.Errorf("stored delivery payload is invalid: %w", err)
	}
	// Rebuild the envelope with a new delivery ID and timestamp while keeping
	// the original event/data.
	return d.deliverPayload(*w, env.Event, env.Data, deliveryID), nil
}

func (d *Dispatcher) deliver(w model.Webhook, event string, data map[string]any, retryOf string) model.WebhookDelivery {
	return d.deliverPayload(w, event, data, retryOf)
}

func (d *Dispatcher) deliverPayload(w model.Webhook, event string, data map[string]any, retryOf string) model.WebhookDelivery {
	now := d.clock().UTC()
	deliveryID := model.NewID("whd")
	env := Envelope{
		ID:        deliveryID,
		Event:     event,
		CreatedAt: now,
		Instance:  d.domain,
		Data:      data,
	}
	body, err := json.Marshal(env)
	if err != nil {
		delivery := model.WebhookDelivery{
			ID: deliveryID, WebhookID: w.ID, WebhookName: w.Name, Event: event, URL: w.URL,
			Status: model.WebhookStatusFailed, Error: truncateText(err.Error(), maxErrorRunes),
			Attempts: 1, RetryOf: retryOf, CreatedAt: now,
		}
		_ = d.st.AddWebhookDelivery(delivery)
		return delivery
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		delivery := model.WebhookDelivery{
			ID: deliveryID, WebhookID: w.ID, WebhookName: w.Name, Event: event, URL: w.URL,
			Payload: string(body), Status: model.WebhookStatusFailed,
			Error: truncateText(err.Error(), maxErrorRunes), Attempts: 1, RetryOf: retryOf, CreatedAt: now,
		}
		_ = d.st.AddWebhookDelivery(delivery)
		return delivery
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "KNOTIA-Webhook/"+release.CurrentVersion)
	req.Header.Set("X-Knotia-Event", event)
	req.Header.Set("X-Knotia-Delivery", deliveryID)
	req.Header.Set("X-Knotia-Timestamp", timestamp)
	req.Header.Set("X-Knotia-Signature", Sign(w.Secret, timestamp, body))

	start := time.Now()
	resp, err := d.client.Do(req)
	duration := time.Since(start).Milliseconds()
	delivery := model.WebhookDelivery{
		ID: deliveryID, WebhookID: w.ID, WebhookName: w.Name, Event: event, URL: w.URL,
		Payload: string(body), Attempts: 1, DurationMS: duration, RetryOf: retryOf, CreatedAt: now,
	}
	if err != nil {
		delivery.Status = model.WebhookStatusFailed
		delivery.Error = truncateText(err.Error(), maxErrorRunes)
	} else {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		delivery.ResponseCode = resp.StatusCode
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			delivery.Status = model.WebhookStatusDelivered
		} else {
			delivery.Status = model.WebhookStatusFailed
			msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
			if text := truncateText(string(snippet), 160); text != "" {
				msg += ": " + text
			}
			delivery.Error = truncateText(msg, maxErrorRunes)
		}
	}
	if err := d.st.AddWebhookDelivery(delivery); err != nil {
		d.logger.Warn("failed to record webhook delivery", "webhook", w.ID, "event", event, "err", err)
	}
	if delivery.Status == model.WebhookStatusDelivered {
		d.logger.Debug("webhook delivered", "webhook", w.ID, "event", event, "status", delivery.ResponseCode, "ms", delivery.DurationMS)
	} else {
		d.logger.Warn("webhook delivery failed", "webhook", w.ID, "event", event, "status", delivery.ResponseCode, "err", delivery.Error)
	}
	return delivery
}
