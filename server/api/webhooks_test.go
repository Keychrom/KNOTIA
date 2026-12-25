package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/webhooks"
)

type apiCapturedWebhook struct {
	event     string
	delivery  string
	timestamp string
	signature string
	body      []byte
}

func TestWebhookAdminAPIAndEvents(t *testing.T) {
	h, _, _ := newTestServer(t)
	adminID, adminToken, _ := registerAccount(t, h, "admin")
	_, bobToken, _ := registerAccount(t, h, "bob")
	bobID, _, _ := registerAccount(t, h, "bob2")
	_ = adminID
	_ = bobID
	_, carolToken, _ := registerAccount(t, h, "carol")
	// carol will be promoted to operator to verify settings.read/write scoping.

	var mu sync.Mutex
	var captured []apiCapturedWebhook
	var fail atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		captured = append(captured, apiCapturedWebhook{
			event: r.Header.Get("X-Knotia-Event"), delivery: r.Header.Get("X-Knotia-Delivery"),
			timestamp: r.Header.Get("X-Knotia-Timestamp"), signature: r.Header.Get("X-Knotia-Signature"), body: body,
		})
		mu.Unlock()
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream down"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer receiver.Close()

	// Non-admin cannot manage webhooks.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks", nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list: status=%d", rec.Code)
	}

	// Empty state.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 0 {
		t.Fatalf("initial list: status=%d body=%s", rec.Code, rec.Body.String())
	}
	events, _ := out["events"].([]any)
	if len(events) != len(model.WebhookEventTypes) {
		t.Fatalf("events catalog = %v", out["events"])
	}

	// Validation errors.
	badCases := []map[string]any{
		{"url": "ftp://example.test/hook", "events": []string{"*"}},
		{"url": "https://example.test/hook", "events": []string{}},
		{"url": "https://example.test/hook", "events": []string{"unknown.event"}},
		{"url": "https://example.test/hook", "events": []string{"*"}, "secret": "short"},
		{"url": "", "events": []string{"*"}},
	}
	for i, body := range badCases {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks", body, adminToken)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad create %d: status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}

	secret := "super-secret-signing-key"
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks", map[string]any{
		"name": "Ops Hook", "url": receiver.URL, "secret": secret,
		"events": []string{"*"}, "enabled": true,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create webhook: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["secret"] != secret {
		t.Fatalf("create response secret mismatch: %v", out["secret"])
	}
	wh, _ := out["webhook"].(map[string]any)
	webhookID, _ := wh["id"].(string)
	if webhookID == "" || wh["secret_set"] != true || wh["enabled"] != true {
		t.Fatalf("unexpected webhook view: %v", wh)
	}

	// List masks secrets.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks", nil, adminToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("list webhooks: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("webhook secret leaked in list response")
	}
	summary, _ := out["summary"].(map[string]any)
	if summary["total"].(float64) != 1 || summary["enabled"].(float64) != 1 {
		t.Fatalf("summary = %v", summary)
	}

	// Operator role can read webhooks (settings.read).
	rec, _ = doJSON(t, h, http.MethodPatch, "/api/v1/admin/users/"+userIDByUsername(t, h, "carol", adminToken), map[string]any{"role": "operator"}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("promote operator: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks", nil, carolToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator list webhooks: %d %s", rec.Code, rec.Body.String())
	}

	// Test endpoint delivers webhook.test immediately.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks/"+webhookID+"/test", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("test webhook: %d %s", rec.Code, rec.Body.String())
	}
	testDelivery, _ := out["delivery"].(map[string]any)
	if testDelivery["status"] != model.WebhookStatusDelivered || testDelivery["event"] != model.WebhookEventTest {
		t.Fatalf("test delivery = %v", testDelivery)
	}
	mu.Lock()
	if len(captured) != 1 || captured[0].event != model.WebhookEventTest {
		t.Fatalf("receiver captured = %+v", captured)
	}
	if captured[0].signature != webhooks.Sign(secret, captured[0].timestamp, captured[0].body) {
		t.Fatalf("test delivery signature mismatch")
	}
	var testEnvelope webhooks.Envelope
	_ = json.Unmarshal(captured[0].body, &testEnvelope)
	if testEnvelope.Instance != "social.example" || testEnvelope.Data["webhook_id"] != webhookID {
		t.Fatalf("test envelope = %+v", testEnvelope)
	}
	mu.Unlock()

	// post.created and post reply.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "webhook hello"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post: %d %s", rec.Code, rec.Body.String())
	}
	postObj, _ := out["post"].(map[string]any)
	postID, _ := postObj["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts/"+postID+"/reply", map[string]any{"content": "webhook reply"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
	}
	// report.created + report.resolved.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/reports", map[string]any{
		"target_type": "post", "target_id": postID, "reason": "spam",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create report: %d %s", rec.Code, rec.Body.String())
	}
	reportID, _ := out["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/reports/"+reportID+"/resolve", map[string]any{
		"action": "resolved", "note": "handled",
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve report: %d %s", rec.Code, rec.Body.String())
	}
	// feedback.created.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/feedback", map[string]any{
		"category": "bug", "subject": "Broken", "message": "Something broke",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create feedback: %d %s", rec.Code, rec.Body.String())
	}
	// account.created.
	registerAccount(t, h, "dave")

	wantEvents := []string{
		"post.created", "post.created", "report.created", "report.resolved", "feedback.created", "account.created",
	}
	// post.created fires twice (post + reply).
	if !waitForCondition(4*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		counts := map[string]int{}
		for _, c := range captured {
			counts[c.event]++
		}
		return counts["post.created"] >= 2 && counts["report.created"] >= 1 &&
			counts["report.resolved"] >= 1 && counts["feedback.created"] >= 1 &&
			counts["account.created"] >= 1
	}) {
		mu.Lock()
		events := make([]string, 0, len(captured))
		for _, c := range captured {
			events = append(events, c.event)
		}
		mu.Unlock()
		t.Fatalf("expected events %v, captured %v", wantEvents, events)
	}

	// Delivery log and status filter.
	if !waitForCondition(3*time.Second, func() bool {
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks/deliveries?webhook_id="+webhookID, nil, adminToken)
		if rec.Code != http.StatusOK {
			return false
		}
		list, _ := out["deliveries"].([]any)
		return len(list) >= 7
	}) {
		t.Fatalf("delivery log did not reach expected size")
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks/deliveries?webhook_id="+webhookID+"&status=delivered", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("deliveries: %d %s", rec.Code, rec.Body.String())
	}
	deliveries, _ := out["deliveries"].([]any)
	if len(deliveries) < 7 {
		t.Fatalf("delivered log count = %d", len(deliveries))
	}
	firstDelivery, _ := deliveries[0].(map[string]any)
	// Check that a post.created payload carries useful fields.
	foundPost := false
	for _, item := range deliveries {
		d, _ := item.(map[string]any)
		if d["event"] != "post.created" {
			continue
		}
		payload, _ := d["payload"].(string)
		if strings.Contains(payload, postID) || strings.Contains(payload, "webhook reply") {
			foundPost = true
			break
		}
	}
	if !foundPost {
		t.Fatalf("post.created delivery payload missing post id/content")
	}
	_ = firstDelivery
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks/deliveries?limit=0", nil, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/admin/webhooks/deliveries?status=nope", nil, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad status status=%d", rec.Code)
	}

	// Failed delivery + retry through the API.
	fail.Store(true)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks/"+webhookID+"/test", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("failing test: %d %s", rec.Code, rec.Body.String())
	}
	failedDelivery, _ := out["delivery"].(map[string]any)
	if failedDelivery["status"] != model.WebhookStatusFailed || failedDelivery["response_code"].(float64) != http.StatusBadGateway {
		t.Fatalf("failed delivery = %v", failedDelivery)
	}
	failedID, _ := failedDelivery["id"].(string)
	fail.Store(false)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks/deliveries/"+failedID+"/retry", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry delivery: %d %s", rec.Code, rec.Body.String())
	}
	retried, _ := out["delivery"].(map[string]any)
	if retried["status"] != model.WebhookStatusDelivered || retried["retry_of"] != failedID {
		t.Fatalf("retried delivery = %v", retried)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks/deliveries/missing/retry", nil, adminToken); rec.Code != http.StatusNotFound {
		t.Fatalf("missing retry status=%d", rec.Code)
	}

	// Update, rotate secret, delete.
	rec, out = doJSON(t, h, http.MethodPatch, "/api/v1/admin/webhooks/"+webhookID, map[string]any{
		"name": "Renamed Hook", "events": []string{"post.created"}, "enabled": false,
	}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch webhook: %d %s", rec.Code, rec.Body.String())
	}
	wh, _ = out["webhook"].(map[string]any)
	if wh["name"] != "Renamed Hook" || wh["enabled"] != false {
		t.Fatalf("updated webhook = %v", wh)
	}
	if _, hasSecret := out["secret"]; hasSecret {
		t.Fatalf("PATCH without secret must not return secret")
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/webhooks/"+webhookID+"/rotate-secret", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate secret: %d %s", rec.Code, rec.Body.String())
	}
	newSecret, _ := out["secret"].(string)
	if newSecret == "" || newSecret == secret {
		t.Fatalf("rotated secret invalid")
	}
	// Disabled webhook must not receive events.
	mu.Lock()
	before := len(captured)
	mu.Unlock()
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "after disable"}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create post after disable: %d", rec.Code)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	after := len(captured)
	mu.Unlock()
	if after != before {
		t.Fatalf("disabled webhook received delivery (%d -> %d)", before, after)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/webhooks/"+webhookID, nil, adminToken)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete webhook: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, h, http.MethodDelete, "/api/v1/admin/webhooks/"+webhookID, nil, adminToken); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing status=%d", rec.Code)
	}
}

func userIDByUsername(t *testing.T, h http.Handler, username, adminToken string) string {
	t.Helper()
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/admin/users", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("list users: %d %s", rec.Code, rec.Body.String())
	}
	users, _ := out["users"].([]any)
	for _, item := range users {
		u, _ := item.(map[string]any)
		if u["username"] == username {
			id, _ := u["id"].(string)
			return id
		}
	}
	t.Fatalf("user %s not found", username)
	return ""
}
