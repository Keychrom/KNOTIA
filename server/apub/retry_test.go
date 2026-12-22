package apub_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/apub"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func newFlakyRemoteAP(t *testing.T, failFirst int32) (*httptest.Server, string, string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users/alice":
			actorID := srv.URL + "/users/alice"
			w.Header().Set("Content-Type", "application/activity+json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                actorID,
				"type":              "Person",
				"preferredUsername": "alice",
				"name":              "Alice",
				"inbox":             srv.URL + "/inbox",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/inbox":
			_, _ = io.Copy(io.Discard, r.Body)
			if hits.Add(1) <= failFirst {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	actorID := srv.URL + "/users/alice"
	return srv, actorID, srv.URL + "/inbox", &hits
}

func TestActivityPubRetryPersistsAndDelivers(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, actorID, inboxURL, hits := newFlakyRemoteAP(t, 2)
	host := strings.TrimPrefix(strings.TrimPrefix(actorID, "http://"), "https://")
	host = strings.Split(host, "/")[0]

	st := store.NewMemory()
	alice := &model.Account{ID: "urn:knotia:user:alice", Username: "alice", Handle: "@alice@local.test", DisplayName: "Alice", CreatedAt: now}
	if err := st.CreateAccount(alice); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, created := st.AddFollow(&model.Follow{
		ID: model.NewID("follow"),
		Follower: model.Author{
			Protocol: model.ProtocolActivityPub, ID: actorID, Handle: "@alice@" + host, DisplayName: "Alice", Instance: host,
		},
		Followee:  model.AuthorFromAccount(alice),
		Protocol:  model.ProtocolActivityPub,
		CreatedAt: now,
	}); !created {
		t.Fatalf("AddFollow failed")
	}
	svc := apub.NewService(st, "https://local.test", "local.test", clock, logger)
	svc.SetRetryBackoff(10*time.Second, 20*time.Second)
	post := model.Post{
		ID: "urn:knotia:post:retry1", Author: model.AuthorFromAccount(alice), Content: "hello AP retry",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "urn:knotia:post:retry1", SourceInstance: "local.test", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	ctx := context.Background()
	deliveries := svc.DeliverPost(ctx, alice, post, nil)
	if len(deliveries) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(deliveries))
	}
	d := deliveries[0]
	if d.Status != model.DeliveryFailed || d.Attempts != 1 || d.NextAttemptAt == nil || d.DeadLetter {
		t.Fatalf("initial AP delivery = %+v", d)
	}
	if hits.Load() != 2 {
		t.Errorf("initial remote hits = %d, want 2 (deliverActivity retries once)", hits.Load())
	}
	jobs := st.ListDeliveryRetries()
	if len(jobs) != 1 || jobs[0].Protocol != model.ProtocolActivityPub || jobs[0].AccountID != alice.ID || jobs[0].Domain != inboxURL || len(jobs[0].Activity) == 0 {
		t.Fatalf("persisted AP retry job = %+v", jobs)
	}

	// Simulate restart: snapshot -> new store -> new service loads the job.
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	st2 := store.NewMemory()
	if err := st2.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	if jobs := st2.ListDeliveryRetries(); len(jobs) != 1 || jobs[0].Protocol != model.ProtocolActivityPub {
		t.Fatalf("reloaded AP retry jobs = %+v", jobs)
	}
	later := now.Add(11 * time.Second)
	clock2 := func() time.Time { return later }
	svc2 := apub.NewService(st2, "https://local.test", "local.test", clock2, logger)
	svc2.SetRetryBackoff(10*time.Second, 20*time.Second)
	svc2.ProcessRetries(ctx)
	got := st2.ListDeliveries(alice.ID)
	if len(got) != 1 || got[0].Status != model.DeliveryDelivered || got[0].Attempts != 2 || got[0].NextAttemptAt != nil || got[0].DeadLetter {
		t.Fatalf("delivery after restart retry = %+v", got)
	}
	if len(st2.ListDeliveryRetries()) != 0 {
		t.Errorf("retry job not removed after delivery")
	}
	if hits.Load() != 3 {
		t.Errorf("remote hits after retry = %d, want 3", hits.Load())
	}
}

func TestActivityPubRetriesDeadLetter(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, actorID, _, _ := newFlakyRemoteAP(t, 1000)
	host := strings.Split(strings.TrimPrefix(strings.TrimPrefix(actorID, "http://"), "https://"), "/")[0]
	st := store.NewMemory()
	alice := &model.Account{ID: "urn:knotia:user:alice", Username: "alice", Handle: "@alice@local.test", DisplayName: "Alice", CreatedAt: now}
	_ = st.CreateAccount(alice)
	_, _ = st.AddFollow(&model.Follow{
		ID:       model.NewID("follow"),
		Follower: model.Author{Protocol: model.ProtocolActivityPub, ID: actorID, Instance: host},
		Followee: model.AuthorFromAccount(alice), Protocol: model.ProtocolActivityPub, CreatedAt: now,
	})
	svc := apub.NewService(st, "https://local.test", "local.test", clock, logger)
	svc.SetRetryBackoff(10 * time.Second)
	post := model.Post{ID: "urn:knotia:post:dead1", Author: model.AuthorFromAccount(alice), Content: "dead", Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "urn:knotia:post:dead1", SourceInstance: "local.test", OriginalTimestamp: now, ReceivedTimestamp: now}}
	res := svc.DeliverPost(context.Background(), alice, post, nil)
	if len(res) != 1 || res[0].Status != model.DeliveryFailed {
		t.Fatalf("initial = %+v", res)
	}
	now = now.Add(11 * time.Second)
	svc.ProcessRetries(context.Background())
	got := st.ListDeliveries(alice.ID)[0]
	if !got.DeadLetter || got.Status != model.DeliveryFailed || got.NextAttemptAt != nil || got.Attempts != 2 {
		t.Fatalf("dead-letter delivery = %+v", got)
	}
	if len(st.ListDeliveryRetries()) != 0 {
		t.Errorf("dead-letter retry job not removed")
	}
}
