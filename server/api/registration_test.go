package api_test

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/api"
	"github.com/knotia-project/knotia/server/interop"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/settings"
	"github.com/knotia-project/knotia/server/store"
)

func newRegistrationTestHandler(t *testing.T) (http.Handler, *store.Memory, *settings.Store) {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	st := store.NewMemory()
	reg := adapter.NewRegistry()
	caps := interop.NewCapabilityManager(reg)
	resolver := interop.NewIdentityResolver(reg, "social.example")
	mapper := interop.NewObjectMapper(clock)
	router := interop.NewRouter(st, reg, caps, resolver, mapper, "social.example", clock)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := api.New(st, router, caps, resolver, "social.example", "*", logger, clock)
	storeCfg, err := settings.Load("")
	if err != nil {
		t.Fatalf("settings.Load: %v", err)
	}
	defaults := map[string]string{
		"registration_policy": model.RegistrationPolicyOpen,
		"edit_window":         "",
		"cors_origin":         "*",
	}
	srv.SetSettings(storeCfg, defaults, func(values map[string]string) error { return nil })
	return srv.Handler(), st, storeCfg
}

func TestRegistrationPolicies(t *testing.T) {
	h, st, settingsStore := newRegistrationTestHandler(t)

	// The first account always works and becomes admin.
	_, adminToken, _ := registerAccount(t, h, "alice")

	rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/registration", nil)
	if rec.Code != http.StatusOK || out["policy"] != model.RegistrationPolicyOpen || out["bootstrap"] != false {
		t.Fatalf("registration info = %d %v", rec.Code, out)
	}

	// Non-admin cannot change the policy.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "closed"})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated policy update status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "closed"}, "not-admin")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("bogus token policy update status=%d, want 401", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "nope"}, adminToken)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid policy status=%d, want 400", rec.Code)
	}

	// Closed rejects registration.
	rec, out = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "closed"}, adminToken)
	if rec.Code != http.StatusOK || out["policy"] != "closed" {
		t.Fatalf("set closed: %d %v", rec.Code, out)
	}
	if v, ok := settingsStore.Get("registration_policy"); !ok || v != "closed" {
		t.Errorf("stored registration_policy = %q ok=%v", v, ok)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "registration_closed" {
		t.Fatalf("closed registration = %d %v", rec.Code, out)
	}

	// Approval creates a pending registration that cannot log in until approved.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "approval"}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set approval status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "bob", "display_name": "Bob", "password": testPassword,
	})
	if rec.Code != http.StatusAccepted || out["pending"] != true {
		t.Fatalf("approval registration = %d %v", rec.Code, out)
	}
	if _, hasToken := out["token"]; hasToken {
		t.Errorf("pending registration must not return a session token")
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "approval_pending" {
		t.Fatalf("pending login = %d %v", rec.Code, out)
	}
	if accounts := st.ListAccounts(); len(accounts) != 1 {
		t.Errorf("pending registration leaked into accounts: %d", len(accounts))
	}

	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/registration", nil, adminToken)
	if rec.Code != http.StatusOK || out["pending_count"].(float64) != 1 {
		t.Fatalf("admin registration = %d %v", rec.Code, out)
	}
	pendingList := out["pending"].([]any)
	pendingID := pendingList[0].(map[string]any)["id"].(string)
	if _, leaked := pendingList[0].(map[string]any)["password_hash"]; leaked {
		t.Errorf("pending view must not expose password_hash")
	}

	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/registration/pending/"+pendingID+"/approve", nil, adminToken)
	if rec.Code != http.StatusOK || out["account"] == nil {
		t.Fatalf("approve pending = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "bob", "password": testPassword})
	if rec.Code != http.StatusOK || out["token"] == nil {
		t.Fatalf("approved login = %d %v", rec.Code, out)
	}

	// Reject removes the pending request permanently.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{"username": "carol", "password": testPassword})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("carol pending = %d %s", rec.Code, rec.Body.String())
	}
	_, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/registration", nil, adminToken)
	carolID := out["pending"].([]any)[0].(map[string]any)["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/admin/registration/pending/"+carolID+"/reject", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("reject pending = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{"username": "carol", "password": testPassword})
	if rec.Code != http.StatusUnauthorized || errorCode(t, out) != "invalid_credentials" {
		t.Fatalf("rejected login = %d %v", rec.Code, out)
	}

	// Invite-only requires valid, usable, unrevoked invite codes.
	rec, _ = doJSON(t, h, http.MethodPut, "/api/v1/admin/registration", map[string]any{"policy": "invite"}, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("set invite status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{"username": "dave", "password": testPassword})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invite_required" {
		t.Fatalf("missing invite = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/invites", map[string]any{
		"note": "for dave", "max_uses": 1, "expires_in_hours": 24,
	}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite = %d %s", rec.Code, rec.Body.String())
	}
	invite := out["invite"].(map[string]any)
	code := invite["code"].(string)
	if code == "" || invite["active"] != true {
		t.Fatalf("invite = %v", invite)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "dave", "password": testPassword, "invite_code": code,
	})
	if rec.Code != http.StatusCreated || out["token"] == nil {
		t.Fatalf("invite registration = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "erin", "password": testPassword, "invite_code": code,
	})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_invite" {
		t.Fatalf("reused invite = %d %v", rec.Code, out)
	}

	// Unlimited invite can be used more than once, then revoking blocks it.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/admin/invites", map[string]any{"note": "open", "max_uses": 0}, adminToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unlimited invite = %d %s", rec.Code, rec.Body.String())
	}
	invite2 := out["invite"].(map[string]any)
	code2 := invite2["code"].(string)
	invite2ID := invite2["id"].(string)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "erin", "password": testPassword, "invite_code": code2,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("unlimited invite first use = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/admin/invites/"+invite2ID, nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke invite = %d %s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]any{
		"username": "frank", "password": testPassword, "invite_code": code2,
	})
	if rec.Code != http.StatusBadRequest || errorCode(t, out) != "invalid_invite" {
		t.Fatalf("revoked invite = %d %v", rec.Code, out)
	}

	// Admin invite list reflects usage/revocation and audit records policy changes.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/invites", nil, adminToken)
	if rec.Code != http.StatusOK || len(out["invites"].([]any)) != 2 {
		t.Fatalf("invite list = %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/admin/audit", nil, adminToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit = %d", rec.Code)
	}
	foundPolicy := false
	for _, raw := range out["entries"].([]any) {
		if raw.(map[string]any)["action"] == "registration.policy" {
			foundPolicy = true
		}
	}
	if !foundPolicy {
		t.Errorf("audit missing registration.policy")
	}
}
