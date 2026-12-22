package knp_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/knp"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestRetryQueuePersistsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock1 := func() time.Time { return now }
	st := store.NewMemory()
	key, err := knp.NewKey("http://127.0.0.1:9999/knp/v1/keys/main")
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	flaky := newFlakyKNP(t, 1)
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
	svc := knp.NewService(st, key, "127.0.0.1:9999", "http://127.0.0.1:9999", clock1, nil)
	svc.SetRetryBackoff(10 * time.Second)
	post := model.Post{
		ID: model.NewID("post"), Author: model.AuthorFromAccount(alice), Content: "persist retry",
		Visibility: model.VisibilityPublic, CreatedAt: now,
		Source: model.Source{Protocol: model.ProtocolKnotia, CanonicalObjectID: "p", SourceInstance: "127.0.0.1:9999", OriginalTimestamp: now, ReceivedTimestamp: now},
	}
	deliveries := svc.DeliverPost(ctx, alice, post, nil)
	if len(deliveries) != 1 || deliveries[0].Status != model.DeliveryFailed {
		t.Fatalf("initial delivery = %+v", deliveries)
	}
	if jobs := st.ListDeliveryRetries(); len(jobs) != 1 || jobs[0].Domain != flaky.host || len(jobs[0].Activity) == 0 {
		t.Fatalf("persisted retry jobs = %+v", jobs)
	}

	// Snapshot and reload into a fresh store (simulating restart).
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	st2 := store.NewMemory()
	if err := st2.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	if jobs := st2.ListDeliveryRetries(); len(jobs) != 1 || jobs[0].Attempts != 1 || jobs[0].NextAttemptAt.IsZero() {
		t.Fatalf("reloaded retry jobs = %+v", jobs)
	}

	// The new service loads the pending job and delivers it when due.
	later := now.Add(11 * time.Second)
	clock2 := func() time.Time { return later }
	svc2 := knp.NewService(st2, key, "127.0.0.1:9999", "http://127.0.0.1:9999", clock2, nil)
	svc2.SetRetryBackoff(10 * time.Second)
	svc2.ProcessRetries(ctx)
	got := st2.ListDeliveries(alice.ID)
	if len(got) != 1 || got[0].Status != model.DeliveryDelivered || got[0].Attempts != 2 {
		t.Fatalf("delivery after restart retry = %+v", got)
	}
	if jobs := st2.ListDeliveryRetries(); len(jobs) != 0 {
		t.Errorf("retry jobs after delivery = %+v", jobs)
	}
	if flaky.hits.Load() != 2 {
		t.Errorf("remote hits = %d, want 2", flaky.hits.Load())
	}
}
