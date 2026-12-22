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

type fakeATProtoSessions struct {
	created int
	deleted string
}

func (f *fakeATProtoSessions) CreateSession(ctx context.Context, accountID, identifier, appPassword string) (string, string, string, error) {
	f.created++
	if appPassword != "good-password" {
		return "", "", "", adapter.ErrUnauthorized
	}
	return "did:plc:alice", "alice.example", "https://pds.example", nil
}

func (f *fakeATProtoSessions) DeleteSession(accountID string) { f.deleted = accountID }

func TestATProtoSessionEndpoint(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	fake := &fakeATProtoSessions{}
	srv.SetATProtoSessionManager(fake)
	h := srv.Handler()

	aliceID, aliceToken, _ := registerAccount(t, h, "alice")
	body := map[string]any{"identifier": "alice.example", "app_password": "good-password"}

	// Authentication is required.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/atproto/session", body)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Wrong app password maps to 401 atproto_auth_failed.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/session", map[string]any{
		"identifier": "alice.example", "app_password": "wrong",
	}, aliceToken)
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "atproto_auth_failed" {
		t.Errorf("wrong password: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Session creation requires a matching verified linked identity.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/session", body, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "forbidden" {
		t.Errorf("unlinked identity: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.deleted != aliceID {
		t.Errorf("session was not discarded on identity mismatch")
	}

	// With a verified linked identity the session is accepted.
	if err := st.AddIdentity(&model.LinkedIdentity{
		ID: model.NewID("identity"), AccountID: aliceID, Protocol: model.ProtocolATProto,
		Identifier: "alice.example", Verified: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("AddIdentity: %v", err)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/session", body, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("session create: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["did"] != "did:plc:alice" || out["handle"] != "alice.example" || out["pds"] != "https://pds.example" {
		t.Errorf("session response = %v", out)
	}
	if _, leaked := out["accessJwt"]; leaked {
		t.Errorf("session response must not include tokens")
	}
}
