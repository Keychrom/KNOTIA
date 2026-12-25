package model

import "time"

// Webhook event names emitted to admin-configured outbound webhooks.
const (
	WebhookEventPostCreated     = "post.created"
	WebhookEventAccountCreated  = "account.created"
	WebhookEventReportCreated   = "report.created"
	WebhookEventReportResolved  = "report.resolved"
	WebhookEventFeedbackCreated = "feedback.created"

	// Security events (v0.8.81).
	WebhookEventSessionCreated               = "session.created"
	WebhookEventSessionRevoked               = "session.revoked"
	WebhookEventTokenCreated                 = "token.created"
	WebhookEventTokenUpdated                 = "token.updated"
	WebhookEventTokenRotated                 = "token.rotated"
	WebhookEventTokenRevoked                 = "token.revoked"
	WebhookEventTwoFactorEnabled             = "two_factor.enabled"
	WebhookEventTwoFactorDisabled            = "two_factor.disabled"
	WebhookEventTwoFactorRecoveryRegenerated = "two_factor.recovery_regenerated"
	WebhookEventTwoFactorReset               = "two_factor.reset"

	WebhookEventTest     = "webhook.test"
	WebhookEventWildcard = "*"
)

// WebhookEventTypes lists the subscribable instance events in display order.
var WebhookEventTypes = []string{
	WebhookEventPostCreated,
	WebhookEventAccountCreated,
	WebhookEventReportCreated,
	WebhookEventReportResolved,
	WebhookEventFeedbackCreated,
	WebhookEventSessionCreated,
	WebhookEventSessionRevoked,
	WebhookEventTokenCreated,
	WebhookEventTokenUpdated,
	WebhookEventTokenRotated,
	WebhookEventTokenRevoked,
	WebhookEventTwoFactorEnabled,
	WebhookEventTwoFactorDisabled,
	WebhookEventTwoFactorRecoveryRegenerated,
	WebhookEventTwoFactorReset,
}

// IsSubscribableWebhookEvent reports whether event is a known subscribable
// event (including the "*" wildcard).
func IsSubscribableWebhookEvent(event string) bool {
	if event == WebhookEventWildcard {
		return true
	}
	for _, known := range WebhookEventTypes {
		if event == known {
			return true
		}
	}
	return false
}

// Webhook is an admin-configured outbound HTTP endpoint notified about
// instance events. Secret is used to compute the HMAC-SHA256 signature and is
// never exposed by list APIs.
type Webhook struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	URL                string     `json:"url"`
	Secret             string     `json:"secret"`
	Events             []string   `json:"events"`
	Enabled            bool       `json:"enabled"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastDeliveryAt     *time.Time `json:"last_delivery_at,omitempty"`
	LastDeliveryStatus string     `json:"last_delivery_status,omitempty"`
	LastDeliveryCode   int        `json:"last_delivery_code,omitempty"`
	DeliveryCount      int        `json:"delivery_count,omitempty"`
	FailureCount       int        `json:"failure_count,omitempty"`
}

// Webhook delivery statuses.
const (
	WebhookStatusDelivered = "delivered"
	WebhookStatusFailed    = "failed"
)

// WebhookDelivery records one outbound webhook POST attempt.
type WebhookDelivery struct {
	ID           string    `json:"id"`
	WebhookID    string    `json:"webhook_id"`
	WebhookName  string    `json:"webhook_name,omitempty"`
	Event        string    `json:"event"`
	URL          string    `json:"url"`
	Payload      string    `json:"payload,omitempty"`
	Status       string    `json:"status"`
	ResponseCode int       `json:"response_code,omitempty"`
	Error        string    `json:"error,omitempty"`
	Attempts     int       `json:"attempts"`
	DurationMS   int64     `json:"duration_ms"`
	RetryOf      string    `json:"retry_of,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// SubscribedTo reports whether the webhook listens to the given event.
func (w Webhook) SubscribedTo(event string) bool {
	if !w.Enabled {
		return false
	}
	for _, e := range w.Events {
		if e == WebhookEventWildcard || e == event {
			return true
		}
	}
	return false
}

// CloneWebhook returns a deep copy of the webhook.
func CloneWebhook(w *Webhook) Webhook {
	if w == nil {
		return Webhook{}
	}
	cp := *w
	cp.Events = append([]string(nil), w.Events...)
	if w.LastDeliveryAt != nil {
		t := *w.LastDeliveryAt
		cp.LastDeliveryAt = &t
	}
	return cp
}
