package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type fakeMover struct {
	store *store.Memory
	calls int
}

func (f *fakeMover) MoveAccount(ctx context.Context, account *model.Account, target string) (*model.MigrationResult, error) {
	f.calls++
	targetAccount, err := f.store.GetAccountByUsername(target)
	if err != nil {
		return nil, err
	}
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	moved := f.store.RedirectFollowee(account.ID, model.AuthorFromAccount(targetAccount), now)
	updated, err := f.store.SetAccountMoved(account.ID, targetAccount.ID, targetAccount.Handle, "", now)
	if err != nil {
		return nil, err
	}
	return &model.MigrationResult{
		Account: *updated, TargetHandle: targetAccount.Handle, TargetAccountID: targetAccount.ID,
		FollowersMoved: moved, MovedAt: now.Format(time.RFC3339),
	}, nil
}

func TestMoveAccountAPIAndMovedGuard(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "localhost")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "localhost", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "localhost", "*", logger, clock)
	srv.SetAccountMover(&fakeMover{store: st})
	h := srv.Handler()
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	_, bobToken, _ := registerAccount(t, h, "bob")

	rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/move", map[string]any{
		"target": "carol", "password": "wrong-password",
	}, aliceToken)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong password status=%d body=%s, want 403", rec.Code, rec.Body.String())
	}
	// Password check happens before target resolution; wrong target with the
	// right password returns 404 via the fake mover.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/move", map[string]any{
		"target": "carol", "password": testPassword,
	}, aliceToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing target status=%d body=%s, want 404", rec.Code, rec.Body.String())
	}
	_, _, _ = registerAccount(t, h, "carol")
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/move", map[string]any{
		"target": "carol", "password": testPassword,
	}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("move: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["account"].(map[string]any)["moved_to_handle"] != "@carol@localhost" {
		t.Errorf("move response = %s", rec.Body.String())
	}

	// The old account can no longer create posts.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/posts", map[string]any{"content": "after move"}, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "account_moved" {
		t.Errorf("post after move status=%d body=%s, want 403 account_moved", rec.Code, rec.Body.String())
	}
	// Second move attempt is rejected.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/accounts/me/move", map[string]any{
		"target": "bob", "password": testPassword,
	}, aliceToken)
	if rec.Code != http.StatusConflict {
		t.Errorf("second move status=%d, want 409", rec.Code)
	}
	// Public account view exposes the moved target.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/accounts/"+aliceID, nil)
	if rec.Code != http.StatusOK || out["moved_to_handle"] != "@carol@localhost" {
		t.Errorf("account view after move = %s", rec.Body.String())
	}
	_ = bobToken
}
