package store

import (
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// MaxWebhookDeliveries caps the persisted webhook delivery log (newest kept).
const MaxWebhookDeliveries = 200

// CreateWebhook stores a new webhook.
func (m *Memory) CreateWebhook(w *model.Webhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.webhooks == nil {
		m.webhooks = make(map[string]*model.Webhook)
	}
	if _, exists := m.webhooks[w.ID]; exists {
		return ErrConflict
	}
	cp := model.CloneWebhook(w)
	m.webhooks[cp.ID] = &cp
	m.webhookOrder = append(m.webhookOrder, cp.ID)
	return nil
}

// GetWebhook returns a webhook by ID.
func (m *Memory) GetWebhook(id string) (*model.Webhook, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	w, ok := m.webhooks[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneWebhook(w)
	return &cp, nil
}

// ListWebhooks returns all webhooks in creation order.
func (m *Memory) ListWebhooks() []model.Webhook {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Webhook, 0, len(m.webhookOrder))
	for _, id := range m.webhookOrder {
		if w := m.webhooks[id]; w != nil {
			out = append(out, model.CloneWebhook(w))
		}
	}
	return out
}

// UpdateWebhook replaces an existing webhook definition.
func (m *Memory) UpdateWebhook(w *model.Webhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.webhooks[w.ID]; !ok {
		return ErrNotFound
	}
	cp := model.CloneWebhook(w)
	m.webhooks[cp.ID] = &cp
	return nil
}

// DeleteWebhook removes a webhook definition. Historical deliveries remain in
// the delivery log for auditing.
func (m *Memory) DeleteWebhook(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.webhooks[id]; !ok {
		return ErrNotFound
	}
	delete(m.webhooks, id)
	for i, existing := range m.webhookOrder {
		if existing == id {
			m.webhookOrder = append(m.webhookOrder[:i], m.webhookOrder[i+1:]...)
			break
		}
	}
	return nil
}

// AddWebhookDelivery appends a delivery record (trimmed to MaxWebhookDeliveries)
// and updates the parent webhook's last-delivery counters for non-test events.
func (m *Memory) AddWebhookDelivery(d model.WebhookDelivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.webhookDeliveries = append(m.webhookDeliveries, d)
	if len(m.webhookDeliveries) > MaxWebhookDeliveries {
		m.webhookDeliveries = append([]model.WebhookDelivery(nil), m.webhookDeliveries[len(m.webhookDeliveries)-MaxWebhookDeliveries:]...)
	}
	if d.Event != model.WebhookEventTest {
		if w := m.webhooks[d.WebhookID]; w != nil {
			ts := d.CreatedAt
			w.LastDeliveryAt = &ts
			w.LastDeliveryStatus = d.Status
			w.LastDeliveryCode = d.ResponseCode
			w.DeliveryCount++
			if d.Status != model.WebhookStatusDelivered {
				w.FailureCount++
			}
		}
	}
	return nil
}

// GetWebhookDelivery returns a delivery record by ID.
func (m *Memory) GetWebhookDelivery(id string) (*model.WebhookDelivery, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := len(m.webhookDeliveries) - 1; i >= 0; i-- {
		if m.webhookDeliveries[i].ID == id {
			cp := m.webhookDeliveries[i]
			return &cp, nil
		}
	}
	return nil, ErrNotFound
}

// ListWebhookDeliveries returns deliveries newest first, optionally filtered
// by webhook ID and status. limit <= 0 returns all matching records.
func (m *Memory) ListWebhookDeliveries(webhookID, status string, limit int) []model.WebhookDelivery {
	m.mu.RLock()
	defer m.mu.RUnlock()
	webhookID = strings.TrimSpace(webhookID)
	status = strings.TrimSpace(status)
	out := make([]model.WebhookDelivery, 0, len(m.webhookDeliveries))
	for i := len(m.webhookDeliveries) - 1; i >= 0; i-- {
		d := m.webhookDeliveries[i]
		if webhookID != "" && d.WebhookID != webhookID {
			continue
		}
		if status != "" && d.Status != status {
			continue
		}
		out = append(out, d)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// CountWebhookDeliveries returns total and failed delivery counts across the
// retained delivery log.
func (m *Memory) CountWebhookDeliveries() (total, failed int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	total = len(m.webhookDeliveries)
	for _, d := range m.webhookDeliveries {
		if d.Status != model.WebhookStatusDelivered {
			failed++
		}
	}
	return total, failed
}

// NowUTC is a small helper used by tests and callers to normalize timestamps.
func NowUTC() time.Time { return time.Now().UTC() }
