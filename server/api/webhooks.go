package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

const (
	maxWebhooks           = 50
	maxWebhookNameRunes   = 100
	maxWebhookURLRunes    = 2048
	minWebhookSecretRunes = 8
	maxWebhookSecretRunes = 200
	maxWebhookEvents      = 20
)

// emitWebhookEvent asynchronously notifies subscribed webhooks. Safe to call
// when no dispatcher is configured.
func (s *Server) emitWebhookEvent(event string, data map[string]any) {
	if s.webhookDispatcher != nil {
		s.webhookDispatcher.Emit(event, data)
	}
}

func generateWebhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func validateWebhookURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", newInvalidInput("url is required")
	}
	if utf8.RuneCountInString(raw) > maxWebhookURLRunes {
		return "", newInvalidInput(fmt.Sprintf("url is too long (max %d characters)", maxWebhookURLRunes))
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", newInvalidInput("url is not a valid URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", newInvalidInput("url must use http or https")
	}
	if u.Hostname() == "" {
		return "", newInvalidInput("url must include a host")
	}
	if u.Fragment != "" {
		return "", newInvalidInput("url must not include a fragment")
	}
	return raw, nil
}

func validateWebhookSecret(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(raw); n < minWebhookSecretRunes || n > maxWebhookSecretRunes {
		return "", newInvalidInput(fmt.Sprintf("secret must be %d-%d characters", minWebhookSecretRunes, maxWebhookSecretRunes))
	}
	return raw, nil
}

func normalizeWebhookEvents(events []string) ([]string, error) {
	if len(events) == 0 {
		return nil, newInvalidInput("events must include at least one event (or *)")
	}
	out := make([]string, 0, len(events))
	seen := make(map[string]bool, len(events))
	for _, raw := range events {
		event := strings.ToLower(strings.TrimSpace(raw))
		if event == "" {
			continue
		}
		if !model.IsSubscribableWebhookEvent(event) {
			return nil, newInvalidInput(fmt.Sprintf("unknown webhook event %q", raw))
		}
		if event == model.WebhookEventWildcard {
			return []string{model.WebhookEventWildcard}, nil
		}
		if seen[event] {
			continue
		}
		seen[event] = true
		out = append(out, event)
	}
	if len(out) == 0 {
		return nil, newInvalidInput("events must include at least one event (or *)")
	}
	if len(out) > maxWebhookEvents {
		return nil, newInvalidInput(fmt.Sprintf("too many events (max %d)", maxWebhookEvents))
	}
	return out, nil
}

func webhookSecretHint(secret string) string {
	if secret == "" {
		return ""
	}
	runes := []rune(secret)
	if len(runes) <= 4 {
		return "••••"
	}
	return "••••" + string(runes[len(runes)-4:])
}

type webhookView struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	URL                string     `json:"url"`
	Events             []string   `json:"events"`
	Enabled            bool       `json:"enabled"`
	SecretSet          bool       `json:"secret_set"`
	SecretHint         string     `json:"secret_hint,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastDeliveryAt     *time.Time `json:"last_delivery_at,omitempty"`
	LastDeliveryStatus string     `json:"last_delivery_status,omitempty"`
	LastDeliveryCode   int        `json:"last_delivery_code,omitempty"`
	DeliveryCount      int        `json:"delivery_count"`
	FailureCount       int        `json:"failure_count"`
}

func webhookToView(w model.Webhook) webhookView {
	events := append([]string(nil), w.Events...)
	if len(events) == 0 {
		events = []string{model.WebhookEventWildcard}
	}
	return webhookView{
		ID: w.ID, Name: w.Name, URL: w.URL, Events: events, Enabled: w.Enabled,
		SecretSet: w.Secret != "", SecretHint: webhookSecretHint(w.Secret),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		LastDeliveryAt: w.LastDeliveryAt, LastDeliveryStatus: w.LastDeliveryStatus,
		LastDeliveryCode: w.LastDeliveryCode,
		DeliveryCount:    w.DeliveryCount, FailureCount: w.FailureCount,
	}
}

func webhookDeliveryView(d model.WebhookDelivery) map[string]any {
	return map[string]any{
		"id": d.ID, "webhook_id": d.WebhookID, "webhook_name": d.WebhookName,
		"event": d.Event, "url": d.URL, "payload": d.Payload,
		"status": d.Status, "response_code": d.ResponseCode, "error": d.Error,
		"attempts": d.Attempts, "duration_ms": d.DurationMS,
		"retry_of": d.RetryOf, "created_at": d.CreatedAt,
	}
}

func (s *Server) webhookSummary(webhooks []model.Webhook) map[string]any {
	total, failed := s.store.CountWebhookDeliveries()
	enabled := 0
	for _, w := range webhooks {
		if w.Enabled {
			enabled++
		}
	}
	return map[string]any{
		"total":      len(webhooks),
		"enabled":    enabled,
		"deliveries": total,
		"delivered":  total - failed,
		"failed":     failed,
	}
}

func (s *Server) handleAdminListWebhooks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	webhooks := s.store.ListWebhooks()
	views := make([]webhookView, 0, len(webhooks))
	for _, wh := range webhooks {
		views = append(views, webhookToView(wh))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"webhooks": views,
		"count":    len(views),
		"events":   model.WebhookEventTypes,
		"summary":  s.webhookSummary(webhooks),
	})
}

func (s *Server) handleAdminCreateWebhook(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Name    string   `json:"name"`
		URL     string   `json:"url"`
		Secret  string   `json:"secret"`
		Events  []string `json:"events"`
		Enabled *bool    `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(s.store.ListWebhooks()) >= maxWebhooks {
		s.writeError(w, newInvalidInput(fmt.Sprintf("too many webhooks (max %d)", maxWebhooks)))
		return
	}
	targetURL, err := validateWebhookURL(req.URL)
	if err != nil {
		s.writeError(w, err)
		return
	}
	events, err := normalizeWebhookEvents(req.Events)
	if err != nil {
		s.writeError(w, err)
		return
	}
	secret := strings.TrimSpace(req.Secret)
	if secret == "" {
		generated, gerr := generateWebhookSecret()
		if gerr != nil {
			s.writeError(w, gerr)
			return
		}
		secret = generated
	} else if secret, err = validateWebhookSecret(secret); err != nil {
		s.writeError(w, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if utf8.RuneCountInString(name) > maxWebhookNameRunes {
		s.writeError(w, newInvalidInput(fmt.Sprintf("name is too long (max %d characters)", maxWebhookNameRunes)))
		return
	}
	if name == "" {
		if u, perr := url.Parse(targetURL); perr == nil {
			name = u.Hostname()
		}
		if name == "" {
			name = "Webhook"
		}
	}
	now := s.clock().UTC()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	wh := &model.Webhook{
		ID:        model.NewID("wh"),
		Name:      name,
		URL:       targetURL,
		Secret:    secret,
		Events:    events,
		Enabled:   enabled,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateWebhook(wh); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "webhooks.create", "webhook", wh.ID, wh.Name)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusCreated, map[string]any{
		"webhook": webhookToView(*wh),
		"secret":  secret,
	})
}

func (s *Server) handleAdminUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	existing, err := s.store.GetWebhook(id)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	var req struct {
		Name    *string   `json:"name"`
		URL     *string   `json:"url"`
		Secret  *string   `json:"secret"`
		Events  *[]string `json:"events"`
		Enabled *bool     `json:"enabled"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	updated := *existing
	updated.UpdatedAt = s.clock().UTC()
	newSecret := ""
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if utf8.RuneCountInString(name) > maxWebhookNameRunes {
			s.writeError(w, newInvalidInput(fmt.Sprintf("name is too long (max %d characters)", maxWebhookNameRunes)))
			return
		}
		if name == "" {
			s.writeError(w, newInvalidInput("name cannot be empty"))
			return
		}
		updated.Name = name
	}
	if req.URL != nil {
		targetURL, uerr := validateWebhookURL(*req.URL)
		if uerr != nil {
			s.writeError(w, uerr)
			return
		}
		updated.URL = targetURL
	}
	if req.Events != nil {
		events, eerr := normalizeWebhookEvents(*req.Events)
		if eerr != nil {
			s.writeError(w, eerr)
			return
		}
		updated.Events = events
	}
	if req.Enabled != nil {
		updated.Enabled = *req.Enabled
	}
	if req.Secret != nil {
		secret, serr := validateWebhookSecret(*req.Secret)
		if serr != nil {
			s.writeError(w, serr)
			return
		}
		updated.Secret = secret
		newSecret = secret
	}
	if err := s.store.UpdateWebhook(&updated); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "webhooks.update", "webhook", updated.ID, updated.Name)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	resp := map[string]any{"webhook": webhookToView(updated)}
	if newSecret != "" {
		resp["secret"] = newSecret
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAdminDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	existing, err := s.store.GetWebhook(id)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	if err := s.store.DeleteWebhook(id); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "webhooks.delete", "webhook", id, existing.Name)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	existing, err := s.store.GetWebhook(id)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	secret, err := generateWebhookSecret()
	if err != nil {
		s.writeError(w, err)
		return
	}
	existing.Secret = secret
	existing.UpdatedAt = s.clock().UTC()
	if err := s.store.UpdateWebhook(existing); err != nil {
		s.writeError(w, err)
		return
	}
	s.audit(current, "webhooks.rotate_secret", "webhook", id, existing.Name)
	writeJSON(w, http.StatusOK, map[string]any{
		"webhook": webhookToView(*existing),
		"secret":  secret,
	})
}

func (s *Server) handleAdminTestWebhook(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.webhookDispatcher == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "webhook dispatcher is not configured"))
		return
	}
	id := r.PathValue("id")
	wh, err := s.store.GetWebhook(id)
	if err != nil {
		s.writeError(w, interop.ErrNotFound)
		return
	}
	delivery := s.webhookDispatcher.Test(*wh)
	s.audit(current, "webhooks.test", "webhook", id, wh.Name)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"delivery": webhookDeliveryView(delivery),
	})
}

func (s *Server) handleAdminWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	q := r.URL.Query()
	webhookID := strings.TrimSpace(q.Get("webhook_id"))
	status := strings.ToLower(strings.TrimSpace(q.Get("status")))
	if status != "" && status != model.WebhookStatusDelivered && status != model.WebhookStatusFailed {
		s.writeError(w, newInvalidInput("status must be delivered or failed"))
		return
	}
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			s.writeError(w, newInvalidInput("limit must be between 1 and 200"))
			return
		}
		limit = n
	}
	deliveries := s.store.ListWebhookDeliveries(webhookID, status, limit)
	views := make([]map[string]any, 0, len(deliveries))
	for _, d := range deliveries {
		views = append(views, webhookDeliveryView(d))
	}
	total, failed := s.store.CountWebhookDeliveries()
	writeJSON(w, http.StatusOK, map[string]any{
		"deliveries": views,
		"count":      len(views),
		"summary": map[string]any{
			"total": total, "delivered": total - failed, "failed": failed,
		},
	})
}

func (s *Server) handleAdminRetryWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.webhookDispatcher == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "webhook dispatcher is not configured"))
		return
	}
	deliveryID := r.PathValue("id")
	delivery, err := s.webhookDispatcher.Retry(deliveryID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, interop.ErrNotFound)
			return
		}
		s.writeError(w, newInvalidInput(err.Error()))
		return
	}
	s.audit(current, "webhooks.retry", "webhook_delivery", delivery.ID, "retry of "+deliveryID)
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"delivery": webhookDeliveryView(delivery),
	})
}

func (s *Server) registerWebhookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/webhooks", s.handleAdminListWebhooks)
	mux.HandleFunc("POST /api/v1/admin/webhooks", s.handleAdminCreateWebhook)
	mux.HandleFunc("GET /api/v1/admin/webhooks/deliveries", s.handleAdminWebhookDeliveries)
	mux.HandleFunc("POST /api/v1/admin/webhooks/deliveries/{id}/retry", s.handleAdminRetryWebhookDelivery)
	mux.HandleFunc("PATCH /api/v1/admin/webhooks/{id}", s.handleAdminUpdateWebhook)
	mux.HandleFunc("DELETE /api/v1/admin/webhooks/{id}", s.handleAdminDeleteWebhook)
	mux.HandleFunc("POST /api/v1/admin/webhooks/{id}/test", s.handleAdminTestWebhook)
	mux.HandleFunc("POST /api/v1/admin/webhooks/{id}/rotate-secret", s.handleAdminRotateWebhookSecret)
}
