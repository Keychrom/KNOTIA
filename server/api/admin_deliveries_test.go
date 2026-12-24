package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type fakeDeliveryRetrier struct {
	st        *store.Memory
	retryable map[string]bool
}

func (f *fakeDeliveryRetrier) DeliveryRetryable(id string) bool { return f.retryable[id] }

func (f *fakeDeliveryRetrier) RetryDelivery(_ context.Context, id string) (*model.Delivery, error) {
	var updated model.Delivery
	f.st.UpdateDelivery(id, func(d *model.Delivery) {
		d.Status = model.DeliveryDelivered
		d.Reason = "delivered after 1 attempts (manual retry)"
		d.DeadLetter = false
		d.NextAttemptAt = nil
		d.Attempts = 1
		updated = *d
	})
	delete(f.retryable, id)
	return &updated, nil
}

func TestAdminDeliveryStatsDetailAndRetry(t *testing.T) {
	h, st, srv := newTestServer(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Minute)
	deliveries := []model.Delivery{
		{ID: "d1", Protocol: model.ProtocolKnotia, Capability: "create", Target: "ok.example", Status: model.DeliveryDelivered, CreatedAt: now},
		{ID: "d2", Protocol: model.ProtocolKnotia, Capability: "create", Target: "bad.example", Status: model.DeliveryFailed, Reason: "timeout", Attempts: 4, DeadLetter: true, CreatedAt: now.Add(time.Second)},
		{ID: "d3", Protocol: model.ProtocolKnotia, Capability: "create", Target: "bad.example", Status: model.DeliveryFailed, Reason: "timeout", Attempts: 1, NextAttemptAt: &next, CreatedAt: now.Add(2 * time.Second)},
		{ID: "d4", Protocol: model.ProtocolActivityPub, Capability: "create", Target: "evil.example", Status: model.DeliveryRefused, Reason: "blocked", CreatedAt: now.Add(3 * time.Second)},
	}
	for _, d := range deliveries {
		st.AddDelivery(d)
	}

	// Non-admins are forbidden.
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries", nil, userToken); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin deliveries status=%d", rec.Code)
	}

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("deliveries: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["total"].(float64) != 4 {
		t.Errorf("total = %v", out["total"])
	}
	summary := out["summary"].(map[string]any)
	if summary["dead_letters"].(float64) != 1 || summary["pending_retries"].(float64) != 1 || summary["failed"].(float64) != 2 {
		t.Errorf("summary = %v", summary)
	}
	domains := out["domains"].([]any)
	if len(domains) != 3 {
		t.Fatalf("domains = %v", domains)
	}
	first := domains[0].(map[string]any)
	if first["domain"] != "bad.example" || first["total"].(float64) != 2 || first["dead_letters"].(float64) != 1 {
		t.Errorf("top domain = %v", first)
	}

	// Domain filter.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries?domain=bad.example", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 2 {
		t.Errorf("domain filter: status=%d count=%v", rec.Code, out["count"])
	}

	// Detail + retry availability.
	fake := &fakeDeliveryRetrier{st: st, retryable: map[string]bool{"d2": true}}
	srv.SetDeliveryRetrier(fake)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries/d2", nil, adminToken)
	if rec.Code != http.StatusOK || out["retryable"] != true || out["domain"] != "bad.example" {
		t.Fatalf("detail: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries/d1", nil, adminToken)
	if rec.Code != http.StatusOK || out["retryable"] != false {
		t.Errorf("delivered detail retryable: %v", out)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/deliveries/nope", nil, adminToken); rec.Code != http.StatusNotFound {
		t.Errorf("missing detail status=%d", rec.Code)
	}

	// Single retry succeeds and updates the delivery.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/deliveries/d2/retry", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["result"].(map[string]any)["delivered"] != true {
		t.Errorf("retry result = %v", out["result"])
	}
	if got, _ := st.GetDelivery("d2"); got.Status != model.DeliveryDelivered || got.DeadLetter {
		t.Errorf("delivery after retry = %+v", got)
	}
	// Already delivered is refused.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/deliveries/d2/retry", nil, adminToken); rec.Code != http.StatusConflict {
		t.Errorf("retry delivered status=%d, want 409", rec.Code)
	}
	// No payload -> conflict.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/deliveries/d3/retry", nil, adminToken); rec.Code != http.StatusConflict {
		t.Errorf("retry without payload status=%d, want 409", rec.Code)
	}

	// Bulk retry all dead letters.
	st.AddDelivery(model.Delivery{
		ID: "d5", Protocol: model.ProtocolKnotia, Capability: "create", Target: "bad.example",
		Status: model.DeliveryFailed, Reason: "timeout", Attempts: 4, DeadLetter: true, CreatedAt: now.Add(4 * time.Second),
	})
	fake.retryable["d5"] = true
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/deliveries/retry", map[string]any{"dead_letter": true}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk retry: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["attempted"].(float64) != 1 || out["delivered"].(float64) != 1 {
		t.Errorf("bulk retry summary = %v", out)
	}
	if got, _ := st.GetDelivery("d5"); got.Status != model.DeliveryDelivered || got.DeadLetter {
		t.Errorf("d5 after bulk retry = %+v", got)
	}
}

func TestAdminFederationEntries(t *testing.T) {
	h, _ := newTestHandler(t)
	_, adminToken, _ := registerAccount(t, h, "alice")
	_, userToken, _ := registerAccount(t, h, "bob")

	rec, _ := doJSON(t, h, http.MethodPut, "/api/v1/admin/federation", map[string]any{
		"mode": "open",
		"blocked_entries": []map[string]any{
			{"domain": "evil.example", "reason": "spam relay"},
		},
	}, userToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("non-admin federation update status=%d", rec.Code)
	}

	rec, out := doJSON(t, h, http.MethodPut, "/api/v1/admin/federation", map[string]any{
		"mode":    "open",
		"blocked": []string{"evil.example"},
		"blocked_entries": []map[string]any{
			{"domain": "evil.example", "reason": "spam relay"},
		},
		"allowed_entries": []map[string]any{
			{"domain": "friend.example", "reason": "trusted"},
		},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("federation update: status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries := out["blocked_entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["reason"] != "spam relay" {
		t.Fatalf("blocked entries = %v", out["blocked_entries"])
	}
	if entries[0].(map[string]any)["added_at"] == nil {
		t.Errorf("entry missing added_at: %v", entries[0])
	}

	// Updating string lists preserves metadata for kept domains.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/admin/federation", map[string]any{
		"mode": "allowlist", "blocked": []string{"evil.example"}, "allowed": []string{"friend.example"},
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("federation preserve: status=%d body=%s", rec.Code, rec.Body.String())
	}
	entries = out["blocked_entries"].([]any)
	if entries[0].(map[string]any)["reason"] != "spam relay" {
		t.Errorf("reason not preserved: %v", entries[0])
	}
	if allowed := out["allowed_entries"].([]any); len(allowed) != 1 || allowed[0].(map[string]any)["reason"] != "trusted" {
		t.Errorf("allowed entries = %v", out["allowed_entries"])
	}

	// Quick block endpoint.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/federation/block", map[string]any{
		"domain": "bad.example", "reason": "delivery failures",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("quick block: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(strings.Join(toStrings(out["blocked"]), ","), "bad.example") {
		t.Errorf("blocked list = %v", out["blocked"])
	}
	badEntries := out["blocked_entries"].([]any)
	found := false
	for _, raw := range badEntries {
		e := raw.(map[string]any)
		if e["domain"] == "bad.example" && e["reason"] == "delivery failures" {
			found = true
		}
	}
	if !found {
		t.Errorf("quick block entry missing: %v", badEntries)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/federation/block", map[string]any{"domain": "not a domain"}, adminToken); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid quick block status=%d", rec.Code)
	}
}

func toStrings(raw any) []string {
	arr, _ := raw.([]any)
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
