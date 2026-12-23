package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

type fakeATProtoOAuth struct {
	accountID   string
	identifier  string
	clientID    string
	redirectURI string
	session     bool
	persisted   bool
	did         string
	handle      string
	pds         string
}

func (f *fakeATProtoOAuth) CreateSession(ctx context.Context, accountID, identifier, appPassword string) (string, string, string, error) {
	f.accountID = accountID
	f.session = true
	f.did, f.handle, f.pds = "did:plc:alice", "alice.example", "https://pds.example"
	return f.did, f.handle, f.pds, nil
}

func (f *fakeATProtoOAuth) DeleteSession(accountID string) {
	f.session = false
	f.persisted = false
	f.did, f.handle, f.pds = "", "", ""
}

func (f *fakeATProtoOAuth) PersistSessionsEnabled() bool { return true }

func (f *fakeATProtoOAuth) SessionPersisted(accountID string) bool {
	return f.session && f.persisted && f.accountID == accountID
}

func (f *fakeATProtoOAuth) SessionInfo(accountID string) (string, string, string, bool) {
	if !f.session || f.accountID != accountID {
		return "", "", "", false
	}
	return f.did, f.handle, f.pds, true
}

func (f *fakeATProtoOAuth) SessionAuthMethod(accountID string) string {
	if !f.session || f.accountID != accountID {
		return ""
	}
	return "oauth"
}

func (f *fakeATProtoOAuth) StartOAuth(ctx context.Context, accountID, identifier, clientID, redirectURI string) (string, string, error) {
	f.accountID = accountID
	f.identifier = identifier
	f.clientID = clientID
	f.redirectURI = redirectURI
	return "https://pds.example/oauth/authorize?client_id=" + clientID + "&request_uri=par-1", "state-1", nil
}

func (f *fakeATProtoOAuth) FinishOAuth(ctx context.Context, state, code, iss string) (string, string, string, string, error) {
	if state != "state-1" || code != "code-1" || iss != "https://pds.example" {
		return "", "", "", "", adapter.ErrInvalidInput
	}
	f.session = true
	f.persisted = true
	f.did, f.handle, f.pds = "did:plc:alice", "alice.example", "https://pds.example"
	return f.accountID, f.did, f.handle, f.pds, nil
}

func TestATProtoOAuthEndpointsAndAutoLink(t *testing.T) {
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
	srv.SetInstanceURL("https://knotia.example")
	fake := &fakeATProtoOAuth{}
	srv.SetATProtoSessionManager(fake)
	h := srv.Handler()
	aliceID, aliceToken, _ := registerAccount(t, h, "alice")

	// Public client metadata is served from the client_id URL and matches it.
	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/atproto/oauth/client-metadata.json", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("client metadata = %d %s", rec.Code, rec.Body.String())
	}
	if out["client_id"] != "https://knotia.example/api/v1/atproto/oauth/client-metadata.json" {
		t.Errorf("client_id = %v", out["client_id"])
	}
	if out["client_uri"] != "https://knotia.example" || out["token_endpoint_auth_method"] != "none" || out["dpop_bound_access_tokens"] != true || out["scope"] != "atproto transition:generic" {
		t.Errorf("client metadata = %v", out)
	}
	redirects, _ := out["redirect_uris"].([]any)
	if len(redirects) != 1 || redirects[0] != "https://knotia.example/api/v1/atproto/oauth/callback" {
		t.Errorf("redirect_uris = %v", out["redirect_uris"])
	}

	// Starting OAuth requires a KNOTIA session and an identifier.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/atproto/oauth/start", map[string]any{"identifier": "alice.example"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated start = %d, want 401", rec.Code)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/oauth/start", map[string]any{"identifier": " "}, aliceToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty identifier start = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/oauth/start", map[string]any{"identifier": "@alice.example"}, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	authorizeURL, _ := out["authorize_url"].(string)
	if !strings.Contains(authorizeURL, "request_uri=par-1") {
		t.Errorf("authorize_url = %q", authorizeURL)
	}
	if fake.identifier != "alice.example" || fake.clientID != "https://knotia.example/api/v1/atproto/oauth/client-metadata.json" || fake.redirectURI != "https://knotia.example/api/v1/atproto/oauth/callback" {
		t.Errorf("StartOAuth inputs = %+v", fake)
	}

	// Callback is unauthenticated (state binds the account), auto-links the
	// Identity, and redirects back to the SPA.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/atproto/oauth/callback?state=state-1&code=code-1&iss=https%3A%2F%2Fpds.example", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?atproto=connected" {
		t.Fatalf("callback = %d location=%q body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if !fake.session {
		t.Errorf("session was not created")
	}
	identities := st.ListIdentities(aliceID)
	if len(identities) != 1 || identities[0].Protocol != model.ProtocolATProto || identities[0].Identifier != "alice.example" || !identities[0].Verified || identities[0].Proof.Method != "atproto-oauth" {
		t.Errorf("auto-linked identity = %+v", identities)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["connected"] != true || out["handle"] != "alice.example" || out["auth_method"] != "oauth" || out["oauth_available"] != true || out["persisted"] != true || out["persist_enabled"] != true {
		t.Errorf("status = %d %v", rec.Code, out)
	}

	// Invalid callback state redirects with an error and does not create a session.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/atproto/oauth/callback?state=wrong&code=code-1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/?atproto=error") {
		t.Errorf("bad callback = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Logout endpoint clears the session.
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["ok"] != true {
		t.Errorf("logout = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, aliceToken)
	if rec.Code != http.StatusOK || out["connected"] != false {
		t.Errorf("status after logout = %d %v", rec.Code, out)
	}
}

func TestATProtoOAuthUnavailableOnLoopbackHTTP(t *testing.T) {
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
	srv.SetInstanceURL("http://127.0.0.1:8787")
	srv.SetATProtoSessionManager(&fakeATProtoOAuth{})
	h := srv.Handler()
	_, token, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/atproto/session", nil, token)
	if rec.Code != http.StatusOK || out["oauth_available"] != false {
		t.Errorf("status oauth_available = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/atproto/oauth/start", map[string]any{"identifier": "alice.example"}, token)
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "atproto_oauth_unavailable" {
		t.Errorf("start on loopback = %d %v", rec.Code, out)
	}
}
