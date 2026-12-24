package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
)

// DeliverySummary aggregates delivery statuses for the admin delivery view.
type DeliverySummary struct {
	Total          int `json:"total"`
	Delivered      int `json:"delivered"`
	Failed         int `json:"failed"`
	Refused        int `json:"refused"`
	Partial        int `json:"partial"`
	DeadLetters    int `json:"dead_letters"`
	PendingRetries int `json:"pending_retries"`
}

// DomainDeliveryStats aggregates delivery outcomes per remote domain.
type DomainDeliveryStats struct {
	Domain         string     `json:"domain"`
	Total          int        `json:"total"`
	Delivered      int        `json:"delivered"`
	Failed         int        `json:"failed"`
	Refused        int        `json:"refused"`
	Partial        int        `json:"partial"`
	DeadLetters    int        `json:"dead_letters"`
	PendingRetries int        `json:"pending_retries"`
	LastDeliveryAt *time.Time `json:"last_delivery_at,omitempty"`
}

func normalizeDeliveryDomain(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	return strings.Trim(d, "/")
}

// deliveryDomain extracts the remote hostname from a delivery target. Targets
// that are object IDs rather than hostnames return an empty string.
func deliveryDomain(d model.Delivery) string {
	t := strings.TrimSpace(d.Target)
	if t == "" {
		return ""
	}
	if strings.Contains(t, "://") {
		if u, err := url.Parse(t); err == nil && u.Hostname() != "" {
			return strings.ToLower(u.Hostname())
		}
		return ""
	}
	if !strings.ContainsAny(t, "/@ ?#") && strings.Contains(t, ".") {
		return normalizeDeliveryDomain(t)
	}
	return ""
}

func summarizeDeliveries(all []model.Delivery) (DeliverySummary, []DomainDeliveryStats) {
	summary := DeliverySummary{Total: len(all)}
	byDomain := make(map[string]*DomainDeliveryStats)
	for _, d := range all {
		tally := func(s *DomainDeliveryStats) {
			s.Total++
			switch d.Status {
			case model.DeliveryDelivered:
				s.Delivered++
			case model.DeliveryFailed:
				s.Failed++
			case model.DeliveryRefused:
				s.Refused++
			case model.DeliveryPartial:
				s.Partial++
			}
			if d.DeadLetter {
				s.DeadLetters++
			}
			if d.NextAttemptAt != nil {
				s.PendingRetries++
			}
			if s.LastDeliveryAt == nil || d.CreatedAt.After(*s.LastDeliveryAt) {
				t := d.CreatedAt
				s.LastDeliveryAt = &t
			}
		}
		switch d.Status {
		case model.DeliveryDelivered:
			summary.Delivered++
		case model.DeliveryFailed:
			summary.Failed++
		case model.DeliveryRefused:
			summary.Refused++
		case model.DeliveryPartial:
			summary.Partial++
		}
		if d.DeadLetter {
			summary.DeadLetters++
		}
		if d.NextAttemptAt != nil {
			summary.PendingRetries++
		}
		if domain := deliveryDomain(d); domain != "" {
			stats := byDomain[domain]
			if stats == nil {
				stats = &DomainDeliveryStats{Domain: domain}
				byDomain[domain] = stats
			}
			tally(stats)
		}
	}
	domains := make([]DomainDeliveryStats, 0, len(byDomain))
	for _, stats := range byDomain {
		domains = append(domains, *stats)
	}
	sort.Slice(domains, func(i, j int) bool {
		if domains[i].Total != domains[j].Total {
			return domains[i].Total > domains[j].Total
		}
		return domains[i].Domain < domains[j].Domain
	})
	return summary, domains
}

func (s *Server) handleAdminDeliveryDetail(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	d, ok := s.store.GetDelivery(id)
	if !ok {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", "delivery not found"))
		return
	}
	retryable := s.deliveryRetrier != nil && d.Status != model.DeliveryDelivered &&
		s.deliveryRetrier.DeliveryRetryable(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"delivery":  d,
		"domain":    deliveryDomain(d),
		"retryable": retryable,
	})
}

type deliveryRetryResult struct {
	ID        string `json:"id"`
	Attempted bool   `json:"attempted"`
	Delivered bool   `json:"delivered"`
	Status    string `json:"status,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Error     string `json:"error,omitempty"`
}

func (s *Server) retryOneDelivery(r *http.Request, id string) deliveryRetryResult {
	result := deliveryRetryResult{ID: id}
	d, ok := s.store.GetDelivery(id)
	if !ok {
		result.Error = "not_found"
		return result
	}
	if d.Status == model.DeliveryDelivered {
		result.Error = "already_delivered"
		result.Status = d.Status
		return result
	}
	if !s.deliveryRetrier.DeliveryRetryable(id) {
		result.Error = "retry_unavailable"
		result.Status = d.Status
		result.Reason = "再送用データが保存されていません（KNP 配信で、0.8.59 以降に失敗した配信のみ再送できます）"
		return result
	}
	result.Attempted = true
	updated, err := s.deliveryRetrier.RetryDelivery(r.Context(), id)
	if err != nil {
		if errors.Is(err, knp.ErrRetryUnavailable) {
			result.Attempted = false
			result.Error = "retry_unavailable"
			result.Reason = "再送用データが保存されていません"
			return result
		}
		result.Error = err.Error()
		return result
	}
	result.Status = updated.Status
	result.Reason = updated.Reason
	result.Delivered = updated.Status == model.DeliveryDelivered
	return result
}

func (s *Server) handleAdminDeliveryRetry(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.deliveryRetrier == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "delivery retry is not available"))
		return
	}
	id := r.PathValue("id")
	result := s.retryOneDelivery(r, id)
	if result.Error == "not_found" {
		s.writeError(w, newAPIError(http.StatusNotFound, "not_found", "delivery not found"))
		return
	}
	if result.Error == "already_delivered" {
		s.writeError(w, newAPIError(http.StatusConflict, "conflict", "delivery is already delivered"))
		return
	}
	if result.Error == "retry_unavailable" {
		s.writeError(w, newAPIError(http.StatusConflict, "retry_unavailable", result.Reason))
		return
	}
	if result.Error != "" {
		s.writeError(w, newAPIError(http.StatusBadGateway, "retry_failed", result.Error))
		return
	}
	d, _ := s.store.GetDelivery(id)
	s.audit(current, "delivery.retry", "delivery", id, fmt.Sprintf("status=%s reason=%s", d.Status, d.Reason))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"result":    result,
		"delivery":  d,
		"retryable": s.deliveryRetrier.DeliveryRetryable(id),
	})
}

func (s *Server) handleAdminDeliveriesRetry(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.deliveryRetrier == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "delivery retry is not available"))
		return
	}
	var req struct {
		IDs        []string `json:"ids"`
		DeadLetter bool     `json:"dead_letter"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	ids := make([]string, 0, len(req.IDs))
	seen := make(map[string]bool)
	addID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for _, id := range req.IDs {
		addID(id)
	}
	if len(req.IDs) == 0 && req.DeadLetter {
		for _, d := range s.store.ListDeliveries("") {
			if d.DeadLetter {
				addID(d.ID)
			}
		}
	}
	if len(ids) == 0 {
		s.writeError(w, fmt.Errorf("%w: select deliveries to retry", interop.ErrInvalidInput))
		return
	}
	const maxBulkRetry = 100
	truncated := 0
	if len(ids) > maxBulkRetry {
		truncated = len(ids) - maxBulkRetry
		ids = ids[:maxBulkRetry]
	}
	results := make([]deliveryRetryResult, 0, len(ids))
	delivered, failed, skipped := 0, 0, 0
	for _, id := range ids {
		res := s.retryOneDelivery(r, id)
		results = append(results, res)
		if res.Error != "" {
			skipped++
		} else if res.Delivered {
			delivered++
		} else {
			failed++
		}
	}
	s.audit(current, "delivery.retry_bulk", "delivery", "batch",
		fmt.Sprintf("attempted=%d delivered=%d failed=%d skipped=%d truncated=%d", len(ids), delivered, failed, skipped, truncated))
	s.hub.publish("refresh", map[string]any{"topic": "admin"})
	writeJSON(w, http.StatusOK, map[string]any{
		"attempted": len(ids),
		"delivered": delivered,
		"failed":    failed,
		"skipped":   skipped,
		"truncated": truncated,
		"results":   results,
	})
}
