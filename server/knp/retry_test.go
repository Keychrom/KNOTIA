package knp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type flakyKNP struct {
	server    *httptest.Server
	host      string
	hits      atomic.Int32
	failFirst atomic.Int32
}

func newFlakyKNP(t *testing.T, failFirst int) *flakyKNP {
	t.Helper()
	f := &flakyKNP{}
	f.failFirst.Store(int32(failFirst))
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/knotia":
			host := strings.TrimPrefix(srv.URL, "http://")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"knotia": "0.1", "instance": srv.URL, "domain": host,
				"keyId": srv.URL + "/knp/v1/keys/main", "publicKey": "",
				"inbox": srv.URL + "/knp/v1/inbox",
			})
		case "/knp/v1/inbox":
			n := int(f.hits.Add(1))
			if int32(n) <= f.failFirst.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	f.server = srv
	f.host = strings.TrimPrefix(srv.URL, "http://")
	return f
}

func TestDeliveryRetrySuccessAndDeadLetter(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	key, err := knp.NewKey("http://127.0.0.1:9999/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}

	// --- succeeds on the third attempt (2 retries) ---
	flaky := newFlakyKNP(t, 2)
	alice := &model.Account{ID: "urn:knotia:user:alice", Username: "alice", Handle: "@alice@127.0.0.1:1", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, created := st.AddFollow(&model.Follow{
		ID:       model.NewID("follow"),
		Follower: model.Author{Protocol: model.ProtocolKnotia, ID: "urn:knotia:user:bob", Instance: flaky.host},
		Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolKnotia, CreatedAt: now,
	}); !created {
		t.Fatalf("AddFollow failed")
	}
	svc := knp.NewService(st, key, "127.0.0.1:9999", "http://127.0.0.1:9999", clock, nil)
	svc.SetRetryBackoff(10*time.Second, 20*time.Second, 30*time.Second)

	post := model.Post{
		ID: model.NewID("post"), Author: model.AuthorFromAccount(alice), Content: "retry me",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "x", SourceInstance: "127.0.0.1:9999", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	deliveries := svc.DeliverPost(ctx, alice, post, nil)
	if len(deliveries) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(deliveries))
	}
	d := deliveries[0]
	if d.Status != model.DeliveryFailed || d.Attempts != 1 || d.NextAttemptAt == nil || d.DeadLetter {
		t.Fatalf("initial delivery = %+v", d)
	}
	if flaky.hits.Load() != 1 {
		t.Fatalf("initial hits = %d, want 1", flaky.hits.Load())
	}

	now = now.Add(11 * time.Second)
	svc.ProcessRetries(ctx)
	got := st.ListDeliveries(alice.ID)[0]
	if got.Status != model.DeliveryFailed || got.Attempts != 2 || got.NextAttemptAt == nil || flaky.hits.Load() != 2 {
		t.Fatalf("after first retry = %+v hits=%d", got, flaky.hits.Load())
	}

	now = now.Add(21 * time.Second)
	svc.ProcessRetries(ctx)
	got = st.ListDeliveries(alice.ID)[0]
	if got.Status != model.DeliveryDelivered || got.Attempts != 3 || got.DeadLetter || got.NextAttemptAt != nil || flaky.hits.Load() != 3 {
		t.Fatalf("after second retry = %+v hits=%d", got, flaky.hits.Load())
	}

	// --- exhausts retries and becomes a dead letter ---
	alwaysFail := newFlakyKNP(t, 100)
	carol := &model.Account{ID: "urn:knotia:user:carol", Username: "carol", Handle: "@carol@127.0.0.1:2", CreatedAt: now}
	if err := st.CreateAccount(carol); err != nil {
		t.Fatalf("CreateAccount carol: %v", err)
	}
	if _, created := st.AddFollow(&model.Follow{
		ID:       model.NewID("follow"),
		Follower: model.Author{Protocol: model.ProtocolKnotia, ID: "urn:knotia:user:dave", Instance: alwaysFail.host},
		Followee: model.AuthorFromAccount(carol), Protocol: model.ProtocolKnotia, CreatedAt: now,
	}); !created {
		t.Fatalf("AddFollow failed")
	}
	svc2 := knp.NewService(st, key, "127.0.0.1:9998", "http://127.0.0.1:9998", clock, nil)
	svc2.SetRetryBackoff(10 * time.Second)
	post2 := model.Post{
		ID: model.NewID("post"), Author: model.AuthorFromAccount(carol), Content: "dead",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "y", SourceInstance: "127.0.0.1:9998", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	if res := svc2.DeliverPost(ctx, carol, post2, nil); len(res) != 1 || res[0].Status != model.DeliveryFailed {
		t.Fatalf("initial dead-letter delivery = %+v", res)
	}
	now = now.Add(11 * time.Second)
	svc2.ProcessRetries(ctx)
	got2 := st.ListDeliveries(carol.ID)[0]
	if !got2.DeadLetter || got2.Status != model.DeliveryFailed || got2.NextAttemptAt != nil || got2.Attempts != 2 {
		t.Fatalf("dead-letter delivery = %+v", got2)
	}
	// The dead-lettered job keeps its payload for a later manual retry.
	if !svc2.DeliveryRetryable(got2.ID) {
		t.Fatalf("dead-letter delivery has no retry payload")
	}
	// Allow the remote to recover, then manually retry.
	alwaysFail.failFirst.Store(0)
	retried, err := svc2.RetryDelivery(ctx, got2.ID)
	if err != nil {
		t.Fatalf("manual retry: %v", err)
	}
	if retried.Status != model.DeliveryDelivered || retried.DeadLetter || retried.NextAttemptAt != nil {
		t.Fatalf("manual retry delivery = %+v", retried)
	}
	if svc2.DeliveryRetryable(got2.ID) {
		t.Errorf("delivered retry should remove its payload")
	}
	if storeJob, ok := st.GetDeliveryRetry(got2.ID); ok {
		t.Errorf("persisted retry job remains after delivery: %+v", storeJob)
	}
}
