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
	did     string
	handle  string
	pds     string
}

func (f *fakeATProtoSessions) CreateSession(ctx context.Context, accountID, identifier, appPassword string) (string, string, string, error) {
	f.created++
	if appPassword != "good-password" {
		return "", "", "", adapter.ErrUnauthorized
	}
	f.did, f.handle, f.pds = "did:plc:alice", "alice.example", "https://pds.example"
	return f.did, f.handle, f.pds, nil
}

func (f *fakeATProtoSessions) DeleteSession(accountID string) {
	f.deleted = accountID
	f.did, f.handle, f.pds = "", "", ""
}

func (f *fakeATProtoSessions) SessionInfo(accountID string) (did, handle, pds string, ok bool) {
	if f.did == "" {
		return "", "", "", false
	}
	return f.did, f.handle, f.pds, true
}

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

	// Session status requires auth and reports disconnected before login.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated status=%d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["connected"] != false {
		t.Errorf("status before session = %d %v", rec.Code, out)
	}

	// A successful PDS login auto-links a verified AT Protocol identity in one
	// step, without a separate identity-link request.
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
	identities := st.ListIdentities(aliceID)
	if len(identities) != 1 || identities[0].Protocol != model.ProtocolATProto || identities[0].Identifier != "alice.example" || !identities[0].Verified || identities[0].Proof.Method != "atproto-password" {
		t.Errorf("auto-linked identities = %+v", identities)
	}
	if fake.deleted != "" {
		t.Errorf("session should stay active after successful login")
	}

	// Status now reports the in-memory session without tokens.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["connected"] != true || out["did"] != "did:plc:alice" || out["handle"] != "alice.example" || out["pds"] != "https://pds.example" {
		t.Errorf("session status = %d %v", rec.Code, out)
	}
	if _, leaked := out["accessJwt"]; leaked {
		t.Errorf("session status must not include tokens")
	}
	if out["oauth_available"] != false {
		t.Errorf("oauth_available without OAuth manager = %v, want false", out["oauth_available"])
	}

	// DELETE logs out and clears the in-memory session.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["ok"] != true {
		t.Errorf("session delete = %d %v", rec.Code, out)
	}
	if fake.deleted != aliceID {
		t.Errorf("DeleteSession account = %q, want %q", fake.deleted, aliceID)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["connected"] != false {
		t.Errorf("status after logout = %d %v", rec.Code, out)
	}
}
